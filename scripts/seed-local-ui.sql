\set ON_ERROR_STOP on
-- Local test fixture only: no UID, registration token, transport, or telemetry.
DO $$ BEGIN
  IF current_database() <> 'postgres' OR inet_server_addr() IS NOT NULL THEN
    RAISE EXCEPTION 'This fixture requires the private local Unix-socket cluster';
  END IF;
END $$;
INSERT INTO ykgo.devices
  (id,owner_id,brand,model,version,app,apk,battery,network,online,screen,
   accessible,injected,remark,memo,group_name,region,ip,latency,client_revoked)
SELECT 'UI-PREVIEW-001',id,'UI测试','界面预览测试机','未上报','未上报','未上报',0,
       '未上报',false,false,false,false,'UI测试设备（非真实设备）',
       '真实本地数据库中的界面测试记录；无UID、无凭证、无遥测、无截图',
       'UI预览','未上报','192.0.2.1',0,true
FROM ykgo.users
WHERE id='00000000-0000-0000-0000-000000000001' AND role='superadmin'
ON CONFLICT (id) DO NOTHING;
