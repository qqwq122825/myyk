#!/usr/bin/env python3
"""Disposable loopback smoke test and restore drill. Never uses an existing DB."""
import os
import pathlib
import socket
import subprocess as sp
import tempfile
import time
import urllib.request
from contextlib import ExitStack

def run(*args, capture=False):
    result=sp.run(args,check=True,text=True,stdout=sp.PIPE if capture else None)
    return result.stdout

def stop(proc):
    proc.terminate()
    code=proc.wait(timeout=15)
    print(pathlib.Path(proc.args[0]).name,'exit',code,flush=True)
    if code: raise RuntimeError(proc.args[0])

def main():
    os.chdir(pathlib.Path(__file__).resolve().parent.parent)
    for key in list(os.environ):
        if key.startswith(('YK_','PG','REDIS_')): del os.environ[key]
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix='ykdrill.',dir='/tmp') as tmp,ExitStack() as cleanup:
        run('go','build','-o',tmp+'/','./cmd/...')
        run('initdb','-D',tmp+'/pg','--no-locale','-E','UTF8','--auth-local=peer','--auth-host=reject',capture=True)
        run('pg_ctl','-D',tmp+'/pg','-l',tmp+'/log','-o',f"-k {tmp} -h '' -p 56372",'-w','start')
        cleanup.callback(run,'pg_ctl','-D',tmp+'/pg','-m','fast','-w','stop')
        redis=sp.Popen(['redis-server','--port','0','--unixsocket',tmp+'/r.sock','--unixsocketperm','700','--dir',tmp,'--save','','--logfile',tmp+'/r.log'])
        cleanup.callback(stop,redis)
        os.environ.update(PGHOST=tmp,PGPORT='56372',YK_SCHEMA='ykdrill',YK_POSTGRES=f'postgres://localhost:56372/postgres?host={tmp}&sslmode=disable',YK_REDIS='unix://'+tmp+'/r.sock')
        for _ in range(2): run(tmp+'/api','migrate')
        sql=['psql','-X','-v','ON_ERROR_STOP=1','-At','-d']
        run(*sql,'postgres','-c',"""INSERT INTO ykdrill.yk_tasks(scope,key,payload,max_attempts) VALUES('fixture','test','abc',2);
         INSERT INTO ykdrill.yk_objects(key,value) VALUES('fixture','xyz');""")
        query="""SELECT (SELECT count(*) FROM ykdrill.schema_migrations),
        (SELECT state||':'||attempts||':'||encode(payload,'hex') FROM ykdrill.yk_tasks WHERE key='test'),
        (SELECT encode(value,'hex') FROM ykdrill.yk_objects WHERE key='fixture')"""
        before=run(*sql,'postgres','-c',query,capture=True)
        start=time.monotonic()
        run('pg_dump','-Fc','-n','ykdrill','-f',tmp+'/backup.dump','postgres')
        mid=time.monotonic()
        run('createdb','drill_restore')
        run('pg_restore','-e','--single-transaction','-d','drill_restore',tmp+'/backup.dump')
        end=time.monotonic()
        after=run(*sql,'drill_restore','-c',query,capture=True)
        if before!=after or 'pending:0:616263|78797a' not in after: raise RuntimeError((before,after))
        print(f'backup {mid-start:.3f}s restore {end-mid:.3f}s bytes {os.stat(tmp+"/backup.dump").st_size} verified {after.strip()}',flush=True)
        os.environ['YK_POSTGRES']=os.environ['YK_POSTGRES'].replace('/postgres?','/drill_restore?')
        os.environ['YK_TEST_POSTGRES']=os.environ['YK_POSTGRES']
        for role in ('api','ws','worker'):
            with socket.socket() as s:
                s.bind(('127.0.0.1',0))
                addr='127.0.0.1:'+str(s.getsockname()[1])
            os.environ['YK_'+role.upper()]=addr
            proc=sp.Popen([tmp+'/'+role])
            cleanup.callback(stop,proc)
            run('sh','deploy/ready.sh',role)
            if proc.poll() is not None: raise RuntimeError(role+' not running')
            opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
            for route in ('healthz','readyz','metrics'):
                with opener.open(f'http://{addr}/{route}',timeout=3) as response:
                    print(role,route,response.status,flush=True)
        os.environ['YK_TEST_PROXY']=os.environ['YK_API']
        run('go','test','-count=1','-v','-run','TestLocalTLSProxy|TestProcessRecovery|TestThreeMonths|TestQueue|TestStore|TestMigrationTransaction','./internal/...')
if __name__=='__main__': main()
