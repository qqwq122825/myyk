#!/usr/bin/env python3
"""Exercise the adapters only against private, short-lived local services."""
from contextlib import ExitStack
from pathlib import Path
import os
import secrets
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.request


def stop(p):
    if p.poll() is None:
        p.terminate()
        try:
            p.wait(timeout=10)
        except subprocess.TimeoutExpired:
            p.kill()
            p.wait()


def main():
    os.chdir(Path(__file__).resolve().parent.parent)
    os.umask(0o077)
    for key in list(os.environ):
        if key.startswith(('YK_', 'MINIO_', 'AWS_', 'REDIS_')):
            del os.environ[key]
    for name in ('redis-server', 'minio', 'go'):
        if not shutil.which(name):
            raise SystemExit('missing ' + name)
    with tempfile.TemporaryDirectory(dir='/tmp',prefix='ykbus.') as tmp, ExitStack() as stack:
        def start(*args, **extra):
            log = stack.enter_context(open(Path(tmp)/(args[0]+'.log'),'wb'))
            p = subprocess.Popen(args,cwd=tmp,env=dict(os.environ, **extra),stdout=log,stderr=log)
            stack.callback(stop,p)
            return p
        sock=tmp+'/redis.sock'
        redis=start('redis-server','--port','0','--unixsocket',sock,'--unixsocketperm','700','--dir',tmp,'--save','')
        with socket.socket() as s:
            s.bind(('127.0.0.1',0))
            addr='127.0.0.1:'+str(s.getsockname()[1])
        user,secret=secrets.token_hex(10),secrets.token_hex(24)
        server=start('minio','server','--address',addr,tmp+'/data',HOME=tmp,MINIO_ROOT_USER=user,
                     MINIO_ROOT_PASSWORD=secret,MINIO_BROWSER='off',MINIO_UPDATE='off')
        url='http://'+addr
        client=urllib.request.build_opener(urllib.request.ProxyHandler({}))
        for _ in range(150):
            if server.poll() is not None or redis.poll() is not None:
                raise RuntimeError('temporary service exited')
            try:
                with client.open(url+'/minio/health/ready',timeout=1) as res:
                    if res.status==200 and os.path.exists(sock):
                        break
            except OSError:
                pass
            time.sleep(.1)
        else:
            raise RuntimeError('service readiness timeout')
        print('Disposable Redis (Unix socket) and MinIO (loopback) ready',flush=True)
        env=dict(os.environ,YK_TEST_REDIS_SOCKET=sock,YK_TEST_MINIO=url,YK_TEST_MINIO_ID=user,YK_TEST_MINIO_SECRET=secret)
        subprocess.run(['go','test','-race','-count=1','-timeout','90s','-v','./internal/routing','./internal/object','./internal/app'],
                       env=env,check=True)


if __name__=='__main__':
    main()
