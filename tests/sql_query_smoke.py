import json, os, pathlib, socket, subprocess, tempfile, time, urllib.request, urllib.error
root=pathlib.Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory(prefix='bi-sql-http-') as d:
 p=pathlib.Path(d);accounts=p/'accounts.json';accounts.write_text(json.dumps({'accounts':[{'username':'super','password':'temporary-test-password'}]}))
 with socket.socket() as s:s.bind(('127.0.0.1',0));port=s.getsockname()[1]
 env=os.environ.copy()
 with (p/'log').open('w+') as log:
  cfg=p/'config.yaml'
  cfg.write_text((root/'configs/config.yaml').read_text().replace('../data/sales.duckdb',str(p/'test.duckdb')).replace('salt: ""','salt: smoke-test-only').replace('accounts.yaml',str(accounts)).replace('port: 8001',f'port: {port}').replace('enabled: false','enabled: true').replace('token: ""','token: http-only-test-token').replace('max_rows: 10000','max_rows: 2').replace('timeout: 30s','timeout: 1s'))
  proc=subprocess.Popen([str(root/'output/ymbi-go'),'--config',str(cfg)],cwd=root,env=env,stdout=log,stderr=log)
  def call(body,path='/api/sql/query'):
   data=json.dumps(body).encode() if body is not None else None
   req=urllib.request.Request(f'http://127.0.0.1:{port}'+path,data=data,headers={'Content-Type':'application/json'})
   try:
    with urllib.request.urlopen(req,timeout=10) as resp:return resp.status,json.load(resp)
   except urllib.error.HTTPError as e:return e.code,json.load(e)
  try:
   for _ in range(100):
    if proc.poll() is not None:log.seek(0);raise RuntimeError(log.read())
    try:
     if call(None,'/api/auth/session')[0]==401:break
    except OSError:time.sleep(.1)
   else:raise AssertionError('startup timeout')
   status,result=call({'token':'wrong','sql':'SELECT 1'});assert status==401,(status,result);assert result['error']['message']=='token错误'
   def query(sql):return call({'token':'http-only-test-token','sql':sql})
   status,result=query("WITH x AS (SELECT 18446744073709551614::HUGEINT AS qty) SELECT qty, 123.45::DECIMAL(18,2) AS amount, NULL::VARCHAR AS missing FROM x")
   assert status==200,(status,result)
   assert result=={'columns':[{'name':'qty','type':'HUGEINT'},{'name':'amount','type':'DECIMAL(18,2)'},{'name':'missing','type':'VARCHAR'}],'rows':[['18446744073709551614','123.45',None]],'row_count':1,'truncated':False},result
   status,result=query('SELECT * FROM range(3)');assert status==200 and result['row_count']==2 and result['truncated'] is True,(status,result)
   status,result=query('SELECT product_id FROM daily_sales WHERE false');assert status==200 and result['rows']==[] and result['columns'][0]['name']=='product_id',(status,result)
   for sql in ['DELETE FROM daily_sales','COMMIT; DELETE FROM daily_sales',"SELECT * FROM read_text('/etc/passwd')",'SET enable_external_access=true']:
    status,result=query(sql);assert status==400,(sql,status,result)
   status,result=query('SELECT sum(sin(i)) FROM range(1000000000000) t(i)');assert status==408 and result['error']['code']=='SQL_QUERY_TIMEOUT',(status,result)
   status,result=query('SELECT 1');assert status==200,(status,result)
   assert call(None,'/api/overview')[0]==401
   print('HTTP passed: independent token auth/401, CTE, dynamic metadata, exact strings/null, empty rows, truncation, read-only/multi-statement/external-access rejection, timeout/408 and session guard unchanged')
  finally:proc.terminate();proc.wait(timeout=10)
