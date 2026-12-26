"""HTTP integration checks; temporary DB/accounts only. No third-party dependencies."""
import csv, io, json, os, pathlib, socket, subprocess, tempfile, time, urllib.request, urllib.error, http.cookiejar
root=pathlib.Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory() as temp:
    temp=pathlib.Path(temp); accounts=temp/'accounts.json'
    accounts.write_text(json.dumps({'accounts':[{'username':'super','password':'test-super'},{'username':'admin','password':'test-admin'}]}))
    with socket.socket() as s: s.bind(('127.0.0.1',0)); port=s.getsockname()[1]
    env=os.environ.copy()
    log=open(temp/'server.log','w+')
    cfg=temp/'config.yaml'
    cfg.write_text((root/'configs/config.yaml').read_text().replace('../data/sales.duckdb',str(temp/'test.duckdb')).replace('salt: ""','salt: smoke-test-only').replace('accounts.yaml',str(accounts)).replace('port: 8001',f'port: {port}').replace('enabled: false','enabled: true').replace('token: ""','token: http-only-test-token').replace('max_rows: 10000','max_rows: 2').replace('timeout: 30s','timeout: 1s'))
    proc=subprocess.Popen([str(root/'output/ymbi-go'),'--config',str(cfg)],cwd=root,env=env,stdout=log,stderr=log)
    base=f'http://127.0.0.1:{port}'
    def client(): return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    super_client=client(); admin_client=client()
    def call(path,data=None,opener=super_client,headers=None):
        h={'X-BI-Request':'1',**(headers or {})}
        if isinstance(data,dict): data=json.dumps(data).encode(); h['Content-Type']='application/json'
        req=urllib.request.Request(base+path,data=data,headers=h)
        try:
            with opener.open(req,timeout=90) as response: return response.status,None if response.status==204 else json.load(response)
        except urllib.error.HTTPError as e: return e.code,json.load(e)
    headers=['年月日','一级渠道','二级渠道','三级渠道','一级品类','二级品类','三级品类','商品ID','商品名称','净有效量','净有效金额','净妥投量','净妥投金额']
    columns=['biz_date','channel_level1','channel_level2','channel_level3','category_level1','category_level2','category_level3','product_id','product_name','net_valid_quantity','net_valid_amount','net_delivered_quantity','net_delivered_amount']
    def upload(rows,mode='append',opener=super_client,encoding='utf-8-sig'):
        text=io.StringIO(newline=''); writer=csv.writer(text); writer.writerow(headers); writer.writerows(rows)
        boundary='BI-Smoke-Boundary'
        body=b''
        for key,value in [('mode',mode),('mapping',json.dumps(dict(zip(columns,headers))))]:
            body+=f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode()
        body+=f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="test.csv"\r\nContent-Type: text/csv\r\n\r\n'.encode()+text.getvalue().encode(encoding)+f'\r\n--{boundary}--\r\n'.encode()
        return call('/api/import',body,opener,{'Content-Type':f'multipart/form-data; boundary={boundary}'})
    def row(day,quantity=3,amount='256.70',product='0060444',channel='米家',first='线下'):
        return [day,first,channel,'自营','生态链','数码家装','健身小件',product,'测试商品,含"引号"',quantity,amount,3,'258.70']
    try:
        for _ in range(100):
            if proc.poll() is not None: raise RuntimeError('Server exited')
            try:
                if call('/api/auth/session')[0]==401: break
            except OSError: time.sleep(.1)
        else: raise AssertionError('Startup timeout')
        assert call('/api/product-groups',opener=client())[0]==401
        assert call('/api/auth/login',{'username':'super','password':'bad'})[0]==401
        assert call('/api/auth/login',{'username':'super','password':'test-super'},headers={'Origin':'https://evil.example'})[0]==403
        assert call('/api/auth/login',{'username':'super','password':'test-super'})[0]==200
        assert call('/api/auth/session')[1]['can_write'] is True
        assert call('/api/auth/login',{'username':'admin','password':'test-admin'},admin_client)[0]==200
        assert call('/api/auth/session',opener=admin_client)[1]['can_export'] is True
        assert call('/api/accounts',opener=client())[0]==401
        assert call('/api/accounts')[1]=={'items':[{'username':'admin','role':'operator'}]}
        viewer=client()
        another=client()
        new_user=dict(username='read1',password='temp-password',role='viewer')
        reset=dict(username='read1',password='next-password')
        assert call('/api/accounts',new_user)[0]==204
        assert call('/api/accounts',new_user)[0]==409
        for invalid in [dict(username=None),dict(username='   '),dict(username='super'),dict(username=' Super '),dict(username='read2',role='super'),dict(username='read2',role='admin'),dict(username='other',password='abc')]:
            assert call('/api/accounts',{**new_user,**invalid})[0]==400
        assert call('/api/accounts/reset-password',dict(reset,username='super'))[0]==400
        assert call('/api/accounts/reset-password',dict(reset,username='missing'))[0]==404
        login=dict(username='read1',password='temp-password')
        for opener in [viewer,another]:
            status,v=call('/api/auth/login',login,opener)
            assert status==200 and v['role']=='viewer' and v['can_read'] and not v['can_write'] and not v['can_export']
            assert call('/api/auth/session',opener=opener)[1]==v
        for opener in [viewer,admin_client]:
            assert call('/api/accounts',opener=opener)==(200,{'items':[{'username':'admin','role':'operator'},{'username':'read1','role':'viewer'}]})
            assert call('/api/accounts',dict(new_user,username='other'),opener)[0]==403
            assert call('/api/accounts/reset-password',reset,opener)[0]==403
            assert call('/api/accounts/delete',dict(username='read1'),opener)[0]==403
            for path in ['/api/targets/cleanup','/api/import','/api/product-groups','/api/product-groups/id/delete','/api/targets','/api/targets/import']:
                assert call(path,{},opener)[0]==403
            assert call('/api/overview',opener=opener)[0]==200
            assert call('/api/analysis/query',dict(start_date='2026-09-01',end_date='2026-09-30',scope='default',product_ids=[]),opener)[0]==200
        assert call('/api/sql/query',dict(token='http-only-test-token',sql='SELECT * FROM auth_accounts'))[0]==400
        assert call('/api/accounts/reset-password',reset)[0]==204
        for opener in [viewer,another]:
            assert call('/api/auth/session',opener=opener)[0]==401
        assert call('/api/auth/login',login,viewer)[0]==401
        assert call('/api/auth/login',reset,viewer)[0]==200
        assert call('/api/auth/logout',{},viewer)[0]==200
        assert call('/api/accounts',dict(new_user, username='ops2',role='operator'))[0]==204
        status,roles=call('/api/auth/login',dict(login,username='ops2'),viewer)
        assert status==200 and roles['role']=='operator' and roles['can_export'] and not roles['can_write']
        assert call('/api/accounts/reset-password',reset,viewer)[0]==403
        assert call('/api/accounts/delete',dict(username='super'))[0]==400
        delete=dict(username='ops2')
        assert call('/api/auth/login',dict(login,username='ops2'),another)[0]==200
        assert call('/api/accounts/delete',delete)[0]==204
        assert call('/api/accounts/delete',delete)[0]==404
        assert call('/api/auth/login',dict(login,username='ops2'),client())[0]==401
        assert call('/api/accounts',dict(new_user,username='ops2'))[0]==204
        for opener in [viewer,another]:
            assert call('/api/auth/session',opener=opener)[0]==401
        print("PASS: viewer and operator permissions, account list, creation, reset, revocation and SQL isolation")
        assert upload([row('2026/9/8')],opener=admin_client)[0]==403
        for path in ['/api/product-groups', '/api/product-groups/unknown/delete', '/api/targets', '/api/targets/import', '/api/targets/']:
            assert call(path,{},opener=admin_client)[0]==403,path

        status,result=upload([row('2026/9/8'),row('2026/09/10')]); assert status==200,(status,result)
        assert result['imported_days']==2 and result['missing_dates']==['2026-09-09']
        assert upload([row('2026/9/10'),row('2026/9/11')])[0]==409
        assert call('/api/overview')[1]['total_records']==2
        for import_mode, day in [('append','2026/9/12'),('overwrite','2026/9/10')]:
            duplicate_one=row(day); duplicate_two=row(day,99,first='其它一级渠道'); duplicate_two[8]='另一个名称'
            status,duplicate_error=upload([duplicate_one,duplicate_two],import_mode)
            assert status==400 and '对应多个名称' in duplicate_error['error']['message'],duplicate_error
            assert call('/api/overview')[1]['total_records']==2
        changed_name=row('2026/9/10',9); changed_name[8]='另一个商品名'
        status,name_error=upload([changed_name],'overwrite')
        assert status==400 and '名称与已有数据不一致' in name_error['error']['message'],name_error
        batch_one=row('2026/9/12',product='new-id'); batch_two=row('2026/9/13',product='new-id'); batch_two[8]='冲突名称'
        status,name_error=upload([batch_one,batch_two])
        assert status==400 and '对应多个名称' in name_error['error']['message'],name_error
        assert call('/api/overview')[1]['total_records']==2
        assert upload([row('2026/9/10',7)],'overwrite')[1]['deleted_records']==1
        assert upload([row('2026/9/10',99),row('2026/2/30')],'overwrite')[0]==400
        assert call('/api/overview')[1]['total_records']==2
        assert call('/api/dimensions',opener=client())[0]==401
        assert call('/api/dimensions')[1]['channels']==[{'level1':'线下','level2':'米家'}]
        assert upload([row('2026/9/11',-2,'-2.50','p2','京东','线上')],encoding='gb18030')[0]==200
        assert upload([row('2025/9/8',1),row('2026/9/6',2),row('2026/9/7',4),row('2024/2/29',5),row('2023/2/28',2)])[0]==200
        # Stale options must never exclude a new channel from the actual totals.
        status,cached_catalog=call('/api/dimensions',opener=admin_client)
        assert status==200 and [item['id'] for item in cached_catalog['products']]==['0060444'],cached_catalog
        period=dict(start_month='2026-09',end_month='2026-09')
        # Empty selection includes all groups, never ungrouped products.
        assert call('/api/trends/query',period)[1]['items'][0]['records']==0
        for invalid in (dict(group_ids=None),dict(group_ids=['']),dict(group_ids=['missing']),dict(product_ids=[]),dict(channels=[])):
            assert call('/api/trends/query',dict(period,**invalid))[0]==400
        assert call('/api/targets/preview',{'month':'2026-09'})[1]['status']=='empty'
        # Restart the temporary test server to exercise a fresh lazy load without a five-minute sleep.
        # The exact expiration boundary and concurrent refresh are covered by SalesDimensionCacheTests.
        command=proc.args
        proc.terminate(); proc.wait(timeout=15)
        proc=subprocess.Popen(command,cwd=pathlib.Path(command[1]).parent if command[0]=='dotnet' else root,env=env,stdout=log,stderr=log)
        for _ in range(100):
            if proc.poll() is not None: raise RuntimeError('Server exited after restart')
            try:
                if call('/api/auth/session')[0]==200: break
            except OSError: time.sleep(.1)
        else: raise AssertionError('Restart timeout')
        status,a=call('/api/analysis/query',{'start_date':'2026-09-08','end_date':'2026-09-10','product_ids':['0060444']},opener=admin_client); assert status==200,a
        assert a['summary']['net_valid_quantity']['current']=='10',a
        assert a['summary']['net_valid_quantity']['previous']=='6',a
        assert a['summary']['net_valid_quantity']['year_ago']=='1',a
        assert a['summary']['net_valid_quantity']['previous_change_pct']=='66.67'
        assert a['summary']['net_valid_amount']['current']=='513.40'
        assert a['periods']['previous']['start_date']=='2026-09-05'
        assert len(a['channels'])==1 and len(a['channels'][0]['products'])==1,a['channels']
        detail=a['channels'][0]['products'][0]
        assert detail['product']['id']=='0060444' and detail['product']['name']=='测试商品,含"引号"',detail
        assert detail['metrics']['net_valid_quantity']['current']=='10',detail
        assert detail['metrics']['net_valid_quantity']['previous']=='6',detail
        assert detail['metrics']['net_valid_quantity']['year_ago']=='1',detail
        assert detail['metrics']['net_valid_quantity']['previous_change_pct']=='66.67',detail
        assert call('/api/analysis/query',{'start_date':'2024-02-01','end_date':'2024-02-29'})[1]['periods']['year_ago']['end_date']=='2023-02-28'
        status,t=call('/api/trends/query',{'start_month':'2026-08','end_month':'2026-09'},opener=admin_client); assert status==200,t
        assert set(a)=={'channels','summary','comparison_rule','periods'}
        assert set(t)=={'items'} and len(t['items'])==2
        assert set(t['items'][0])=={'records','month','status','metrics','channels'}
        assert t['items'][0]['records']==0 and t['items'][0]['metrics']['net_valid_amount']=='0.00'
        assert t['items'][1]['records']==0
        prod_name='测试商品,含"引号"'
        status,catalog=call('/api/dimensions',opener=admin_client)
        assert status==200 and len(catalog['products'])==2,catalog
        assert all(set(member)=={'id','name'} for member in catalog['products']),catalog
        assert call('/api/product-groups')[1]=={'items':[]}
        group_ids={}
        group_names={product:prod_name+product for product in ['0060444','p2']}
        for product_id in ['0060444','p2']:
            status,group=call('/api/product-groups',{'name':group_names[product_id],'members':[{'id':product_id,'name':prod_name}]},opener=super_client)
            assert status==200,group
            group_ids[product_id]=group['id']
        group_id=group_ids['0060444']
        query='/api/trends/query'
        trend=call(query,dict(period,start_month='2026-08'))[1]['items']
        august,september=trend
        assert [v['name'] for v in august['channels']]==['京东','米家','SO','SI']
        assert all(c['metrics']['net_valid_amount']=='0.00' and c['records']==0 for c in august['channels'])
        assert september['records']==5 and september['metrics']['net_valid_quantity']=='14',september
        assert call(query,dict(period,group_ids=[group_id,group_ids['p2'],group_id]))[1]['items']==[september]
        subset=call(query,dict(period,group_ids=[group_ids['p2']]))[1]['items'][0]
        assert subset['records']==1 and subset['metrics']['net_valid_amount']=='-2.50'
        assert [(c['type'],c['metrics']['net_valid_quantity']) for c in subset['channels']]==[('channel','-2'),('so','0'),('si','-2')]
        assert all(set(c)=={'type','name','metrics','records'} for c in september['channels'])

        daily=dict(granularity='day',start_date='2026-09-10',end_date='2026-09-11',group_ids=[group_id, group_ids['p2']])
        for invalid in (dict(group_ids=[]),dict(group_ids=None),dict(group_ids=['missing']),dict(start_date='2026-09-12'),
                        dict(granularity='week'),dict(start_month='2026-09'),dict(previous=dict(start_date='2026-09-05'))):
            assert call(query,dict(daily,**invalid))[0]==400,invalid
        assert call(query,{k:v for k,v in daily.items() if k!='group_ids'})[0]==400
        status,daily_result=call(query,daily,opener=admin_client)
        assert status==200,daily_result
        assert daily_result['previous']==dict(start_date='2026-09-08',end_date='2026-09-09')
        def quantity(row):return row['metrics']['net_valid_quantity']
        assert [quantity(item) for item in daily_result['items']]==['7','-2']
        assert [quantity(item) for item in daily_result['summary']]==['5','-2','7','7','5']
        assert daily_result['summary'][0]['growth']['net_valid_quantity']=='66.67',daily_result
        assert daily_result['summary'][1]['growth']['net_valid_quantity'] is None
        assert [quantity(c) for c in daily_result['items'][1]['channels']]==['-2','0','0','-2']
        one=call(query,dict(daily,start_date='2026-09-12',end_date='2026-09-12'))[1]
        assert one['summary'][1]['name']=='京东' and quantity(one['summary'][1])=='0'
        custom_days=call(query,dict(daily,group_ids=[group_id],start_date='2026-09-09',
            previous=dict(start_date='2026-09-06',end_date='2026-09-07')))[1]
        assert [quantity(day) for day in custom_days['items']]==['0','7','0']
        assert custom_days['summary'][0]['previous']['net_valid_quantity']=='6'
        assert len(custom_days['summary'])==4
        print('PASS: group daily trends, channel gaps, required selection, virtual totals and comparisons')
        def order():
            return [item['id'] for item in call('/api/product-groups')[1]['items']]
        def reorder(ids,opener=super_client):
            return call('/api/product-groups/reorder',dict(group_ids=ids),opener)
        original=list(group_ids.values())
        assert order()==original
        assert reorder(original,admin_client)[0]==403
        assert call('/api/auth/login',reset,viewer)[0]==200
        assert reorder(original,viewer)[0]==403
        assert reorder(original,client())[0]==401
        assert call('/api/product-groups/reorder',dict(group_ids=original,priority=1))[0]==400
        for ids,code in [(None,400),([],400),([group_id,group_id],400),([group_id],409),([group_id,'missing'],409),([group_id,None],400),(original+['x'],409)]:
            assert reorder(ids)[0]==code,ids
            assert order()==original
        for ids in [original[::-1],original[::-1],original]:
            status,result=reorder(ids)
            assert status==204 and order()==ids,(ids,status,result,order())
        print('PASS: group order, duplicate/stale ID rejection, authorization, repeated swaps')
        assert call('/api/product-groups',{'id':group_id,'name':'不应修改','members':[{'id':'0060444','name':prod_name}]},opener=admin_client)[0]==403
        assert call(f'/api/product-groups/{group_id}/delete',{},opener=admin_client)[0]==403
        assert next(group for group in call('/api/product-groups',opener=admin_client)[1]['items'] if group['id']==group_id)['name']==group_names['0060444']
        assert call('/api/product-groups',{'name':'重复组','members':[{'id':'p2','name':prod_name}]},opener=super_client)[0]==400
        status,targets=call('/api/targets?month=2026-09',opener=admin_client); assert status==200,targets
        assert [(item['channel_level2'],item['group_id'],item['group_name']) for item in targets['items']]==[('京东',group_ids['p2'],group_names['p2']),('米家',group_ids['0060444'],group_names['0060444'])],targets
        assert all(item['targets']['net_valid_quantity'] is None for item in targets['items']),targets
        # channel_level2 cannot be null/empty and first-time target setup must include all 4 non-null fields.
        assert call('/api/targets',{'month':'2026-09','items':[{'channel_level2':None,'group_id':group_ids['0060444'],'group_name':group_names['0060444'],'targets':{'net_valid_quantity':'1000','net_valid_amount':'100','net_delivered_quantity':'100','net_delivered_amount':'100'}}]},opener=super_client)[0]==400
        assert call('/api/targets',{'month':'2026-09','items':[{'channel_level2':'米家','group_id':group_ids['0060444'],'group_name':group_names['0060444'],'targets':{'net_valid_quantity':'1000'}}]},opener=super_client)[0]==400
        status,saved_targets=call('/api/targets',{'month':'2026-09','items':[{'channel_level2':'米家','group_id':group_ids['0060444'],'group_name':group_names['0060444'],'targets':{'net_valid_quantity':'1000','net_valid_amount':'59900.5','net_delivered_quantity':'950','net_delivered_amount':'56905'}}]},opener=super_client)
        assert status==200,saved_targets
        mijia_item=next(item for item in saved_targets['items'] if item['channel_level2']=='米家')
        assert len(saved_targets['items'])==1
        assert mijia_item['targets']=={'net_valid_quantity':'1000','net_valid_amount':'59900.50','net_delivered_quantity':'950','net_delivered_amount':'56905.00'},saved_targets
        assert len(call('/api/targets?month=2026-09')[1]['items'])==2
        # Subsequent update can modify a single field while keeping other fields intact; null is rejected.
        status,patched_targets=call('/api/targets',{'month':'2026-09','items':[{'channel_level2':'米家','group_id':group_ids['0060444'],'group_name':group_names['0060444'],'targets':{'net_valid_amount':'61000.25'}}]},opener=super_client)
        assert status==200,patched_targets
        mijia_patched=next(item for item in patched_targets['items'] if item['channel_level2']=='米家')
        assert mijia_patched['targets']=={'net_valid_quantity':'1000','net_valid_amount':'61000.25','net_delivered_quantity':'950','net_delivered_amount':'56905.00'},patched_targets
        # Preview is gated while (京东, p2, prod_name) still has no target set.
        status,gated_preview=call('/api/targets/preview',{'month':'2026-09'},opener=admin_client)
        assert status==200 and gated_preview['status']=='incomplete' and gated_preview['total_count']==2 and gated_preview['unset_count']==1,gated_preview
        assert call('/api/targets',{'month':'2026-09','items':[{'channel_level2':'京东','group_id':group_ids['p2'],'group_name':group_names['p2'],'targets':{'net_valid_quantity':'2','net_valid_amount':'20','net_delivered_quantity':'2','net_delivered_amount':'20'}}]},opener=super_client)[0]==200
        status,full_preview=call('/api/targets/preview',{'month':'2026-09'},opener=admin_client)
        assert status==200 and full_preview['status']=='ready' and len(full_preview['items'])==2,full_preview
        full_preview['items'].sort(key=lambda item: 0 if item['id']==group_ids['0060444'] else 1)
        assert [c['name'] for c in full_preview['items'][0]['channels']]==['米家','SO','SI'],full_preview['items'][0]['channels']
        assert full_preview['items'][0]['channels'][0]['metrics']['net_valid_amount']['target']=='61000.25',full_preview['items'][0]
        assert full_preview['items'][1]['channels'][0]['metrics']['net_valid_quantity']['target']=='2',full_preview['items'][1]
        # Different lengths, independent defaults and explicit dates for both comparisons.
        current=dict(start_date='2026-09-08',end_date='2026-09-10',product_ids=['0060444'])
        prev=dict(start_date='2026-09-06',end_date='2026-09-06')
        yoy=dict(start_date='2026-09-07',end_date='2026-09-08')
        status,single=call('/api/analysis/query',dict(current,year_ago=yoy))
        assert status==200 and single['periods']['previous']==a['periods']['previous'] and single['summary']['net_valid_quantity']['year_ago']=='7',single
        status,both=call('/api/analysis/query',dict(current,previous=prev,year_ago=yoy))
        assert status==200 and both['comparison_rule']=='custom' and both['periods']['previous']['expected_days']==1,both
        for metrics in (both['summary'],both['channels'][0]['metrics'],both['channels'][0]['products'][0]['metrics']):
            q=metrics['net_valid_quantity']
            assert (q['current'],q['previous'],q['year_ago'],q['previous_change_pct'],q['year_change_pct'])==('10','2','7','400.00','42.86'),q
        status,custom=call('/api/targets/preview',dict(month='2026-09',previous=prev,year_ago=yoy))
        assert status==200 and custom['periods']['previous']==prev and custom['periods']['year_ago']==yoy,custom
        assert custom['previous_month'] is None and custom['year_ago_month'] is None
        group=next(g for g in custom['items'] if g['id']==group_id)
        for ch in group['channels']:
            q=ch['metrics']['net_valid_quantity']
            assert (q['current'],q['previous'],q['year_ago'],q['target'])==('16','2','7','1000'),q
        partial=call('/api/targets/preview',dict(month='2026-09',previous=prev))[1]
        assert partial['year_ago_month']=='2025-09' and partial['periods']['year_ago']['end_date']=='2025-09-30'
        for path,body in [('/api/analysis/query',current),('/api/targets/preview',dict(month='2026-09'))]:
            for bad in ({},dict(start_date='2026-10-01'),dict(prev,end_date='2026-09-05'),dict(prev,end_date='2026-02-29'),dict(prev,end_date='2050-01-01')):
                for key in ('previous','year_ago'):
                    assert call(path,{**body,key:bad})[0]==400,(path,key,bad)
        print('PASS: independent comparison ranges, defaults, summary, channels, products, targets and validation')
        # SO excludes 京东 so p2's SO target is 0, while SI includes 京东 so p2's SI target is 2.
        assert full_preview['items'][1]['channels'][1]['metrics']['net_valid_quantity']['target']=='0',full_preview['items'][1]
        assert full_preview['items'][1]['channels'][2]['metrics']['net_valid_quantity']['target']=='2',full_preview['items'][1]
        assert call('/api/targets',{'month':'2026-09','items':[{'channel_level2':'米家','group_id':group_ids['0060444'],'group_name':group_names['0060444'],'targets':{'net_valid_quantity':None}}]},opener=super_client)[0]==400
        assert call('/api/targets',{'month':'2026-09','items':[{'channel_level2':'米家','group_id':group_ids['0060444'],'group_name':group_names['0060444'],'targets':{'net_valid_quantity':'-1'}}]},opener=super_client)[0]==400
        # Headerless 6-column CSV target upload via POST /api/targets/import (super only, supports quoted names & BOM).
        def upload_targets(target_rows,opener=super_client,encoding='utf-8-sig'):
            buf=io.StringIO(newline=''); csv.writer(buf).writerows(target_rows)
            b='BI-Target-Boundary'
            payload=f'--{b}\r\nContent-Disposition: form-data; name="month"\r\n\r\n2026-09\r\n--{b}\r\nContent-Disposition: form-data; name="file"; filename="targets.csv"\r\nContent-Type: text/csv\r\n\r\n'.encode()+buf.getvalue().encode(encoding)+f'\r\n--{b}--\r\n'.encode()
            return call('/api/targets/import',payload,opener,{'Content-Type':f'multipart/form-data; boundary={b}'})
        assert upload_targets([['二级渠道','商品组名称','净有效量','净有效金额','净妥投量','净妥投金额'],['米家',group_names['0060444'],'500','5000','500','5000']])[0]==400
        status,csv_targets=upload_targets([['米家',group_names['0060444'],'1200','72000.5','1150','69000'],['京东',group_names['p2'],'5','55.5','5','55.5']])
        assert status==200 and csv_targets['imported_rows']==2 and csv_targets['updated_count']==2 and csv_targets['inserted_count']==0,csv_targets
        assert set(csv_targets)=={'completed_at','imported_rows','inserted_count','updated_count'}
        assert [v['type'] for v in full_preview['items'][0]['channels']]==['channel','so','si']
        assert next(x for x in call('/api/targets?month=2026-09')[1]['items'] if x['channel_level2']=='米家')['targets']['net_valid_amount']=='72000.50',csv_targets
        assert call('/api/trends/query',{'start_month':'2026-09','end_month':'2026-08'})[0]==400
        assert call('/api/trends/query',{'start_month':'2026-09','end_month':'2026-09','product_ids':None})[0]==400
        assert call('/api/trends/query',{'start_month':'2026-09','end_month':'2026-09','unknown':True})[0]==400
        assert call('/api/analysis/query',{'start_date':'2026-09-01','end_date':'2026-09-30','product_ids':[123]})[0]==400
        if os.environ.get('BI_V2_DLL'):
            checks=[('/api/'+p,None) for p in ('auth/session','overview','product-groups','targets')]
            checks += [('/api/analysis/query', dict(start_date=start,end_date=end,scope=scope,product_ids=ids))
                    for start,end in [('2026-09-01','2026-09-30'),('2026-09-08','2026-09-10'),('2024-02-01','2024-02-29')]
                    for scope in ('default','so','si') for ids in ([],['p2'],['missing'])]
            # Monthly trends now use group IDs, a different contract from V2.
            expected=[call('/api/targets?month=2026-09') if q[0]=='/api/targets' else call(*q) for q in checks]
            for q,(_,value) in zip(checks,expected):
                if q[0] in ('/api/targets','/api/targets/preview'):
                    assert value.pop('orphan_targets')==[]
                if q[0]=='/api/targets':
                    value.pop('month')
                    value.pop('available_months')
            def replace_server(command):
                global proc
                proc.terminate();proc.wait(timeout=15)
                proc=subprocess.Popen(command,cwd=pathlib.Path(command[1]).parent if command[0]=='dotnet' else root,env=env,stdout=log,stderr=log)
                for _ in range(200):
                    if proc.poll() is not None:raise RuntimeError('server stopped')
                    try:
                        if call('/api/auth/login',{'username':'super','password':'test-super'})[0]==200:return
                    except OSError: pass
                    time.sleep(.1)
                raise AssertionError('session not recovered')
            replace_server(['dotnet',os.environ['BI_V2_DLL'],'--urls',base,'--database',str(temp/'test.duckdb'),'--accounts-config',str(accounts)])
            for q,want in zip(checks,expected):
                path,body=q
                code,v=call(path,body)
                assert code==200 and want[0]==200,(path,code,want)
                if path=='/api/auth/session':
                    v['can_write']=v.pop('can_import')
                    for key in ('role','can_read','can_export','expires_at'):
                        v.pop(key,None)
                        want[1].pop(key,None)
                if path=='/api/analysis/query':
                    v.pop('products');v.pop('product_ids')
                    v['summary']=v.pop('metrics')
                    v['channels']=v.pop('rows')
                    for row_data in v['channels']:
                        row_data['channel']={'level1':row_data.pop('channel_level1'),'level2':row_data.pop('channel_level2')}
                        row_data['products']=[dict(product=dict(id=d['id'],name=d['name']),metrics=d['metrics']) for d in row_data.pop('details')]
                if path=='/api/product-groups':
                    v.pop('products')
                    for g in v['items']:g['members']=[dict(id=m['product_id'],name=m['product_name']) for m in g['members']]
                if path=='/api/targets':
                    for entry in v['items']:
                        entry['group_id']=entry.pop('id')
                        entry['group_name']=entry.pop('name')
                if path=='/api/targets/preview':
                    want[1].pop('periods')
                    v['total_count']=v.pop('total_items')
                    v['status']='ready' if v.pop('ready') else 'incomplete' if v['total_count'] else 'empty'
                    for group in v['items']:
                        for channel in group['channels']:
                            channel.pop('channel_level1')
                            channel['name']=channel.pop('channel_level2')
                            channel['type']=channel['name'].lower() if channel.pop('is_virtual') else 'channel'
                got=code,v
                assert got==want,(q,str(got)[:900],str(want)[:900])
            replace_server(command)
            print('PASS:',len(checks),'C# and Go response comparisons on shared temporary database')
        assert call('/api/targets')[0]==400
        assert call('/api/targets?month=2026-13')[0]==400
        assert call('/api/targets/cleanup',{},opener=admin_client)[0]==403
        assert call('/api/targets/cleanup',{})==(200,dict(deleted_rows=0))
        source=call('/api/targets?month=2026-09')[1]
        assert source['orphan_targets']==[]
        assert source['available_months']==['2026-09'] and source['month']=='2026-09',source
        assert call('/api/targets/preview',{'month':'2027-01'})[1]['unset_count']==2
        draft=json.loads(json.dumps(source['items']))
        draft[0]['targets']['net_valid_quantity']='811'
        new_month=dict(month='2027-01',items=draft,create_only=True)
        assert call('/api/targets',new_month,opener=admin_client)[0]==403
        assert call('/api/targets',dict(new_month,month='2027-01-01'))[0]==400
        assert call('/api/targets',dict(new_month,items=draft+[draft[0]]))[0]==400
        assert call('/api/targets?month=2027-01')[1]['available_months']==['2026-09']
        assert call('/api/targets',new_month,opener=super_client)[0]==200
        assert call('/api/targets',new_month,opener=super_client)[0]==409
        assert call('/api/targets?month=2027-01')[1]['items']==draft
        assert call('/api/targets?month=2026-09')[1]['items']==source['items']
        preview=call('/api/targets/preview',{'month':'2027-01'})[1]
        assert preview['status']=='ready' and next(g for g in preview['items'] if g['id']==draft[0]['group_id'])['channels'][0]['metrics']['net_valid_quantity']['target']=='811',preview
        assert [g['id'] for g in preview['items']]==original
        assert reorder(original[::-1])[0]==204
        preview['items'].reverse()
        assert call('/api/targets/preview',{'month':'2027-01'})[1]==preview
        renamed='1筋膜枪3迷你版'
        assert call('/api/product-groups',{'id':group_id,'name':renamed,'members':[{'id':'0060444','name':prod_name}]},opener=super_client)[0]==200
        assert order()==original[::-1]
        for month,rows in [('2026-09',source['items']),('2027-01',draft)]:
            expected=[dict(r,group_name=renamed) if r['group_id']==group_id else r for r in rows]
            assert call('/api/targets?month='+month)[1]['items']==expected
        renamed_preview=[dict(g,name=renamed) if g['id']==group_id else g for g in preview['items']]
        assert call('/api/targets/preview',{'month':'2027-01'})[1]==dict(preview,items=renamed_preview)
        edited=dict(next(r for r in source['items'] if r['group_id']==group_id),group_name=renamed)
        assert call('/api/targets',dict(month='2026-09',items=[edited]))[0]==200
        values=[edited['targets'][key] for key in columns[-4:]]
        assert upload_targets([[edited['channel_level2'],renamed,*values]])[0]==200
        assert upload_targets([[edited['channel_level2'],group_names['0060444'],*values]])[0]==400
        assert reorder(original)[0]==204
        remove_path=f'/api/product-groups/{group_id}/delete'
        confirm=dict(group_name=renamed,confirm_delete_targets=True)
        assert call(remove_path,{})[0]==400
        assert call(remove_path,dict(confirm,confirm_delete_targets=False))[0]==400
        assert call(remove_path,dict(confirm,group_name=group_names['0060444']))[0]==409
        assert call(remove_path,confirm,opener=admin_client)[0]==403
        assert call(remove_path,confirm,opener=viewer)[0]==403
        assert len(call('/api/targets?month=2026-09')[1]['items'])==2
        sales=call('/api/overview')[1]
        assert call(remove_path,confirm)[0]==204
        assert call(query,period)[1]['items']==[subset]
        assert call(query,dict(period,group_ids=[group_id]))[0]==400
        assert call('/api/overview')[1]==sales
        assert call('/api/targets',dict(month='2026-09',items=[edited]))[0]==400
        for month,rows in [('2026-09',source['items']),('2027-01',draft)]:
            remaining=[r for r in rows if r['group_id']!=group_id]
            assert call('/api/targets?month='+month)[1]['items']==remaining
            result=call('/api/targets/preview',dict(month=month))[1]
            assert result['status']=='ready' and [g['id'] for g in result['items']]==[group_ids['p2']]
        future=call('/api/targets?month=2027-02')[1]
        assert future['available_months']==['2027-01','2026-09'] and len(future['items'])==1
        # A new member contributes to an existing month's actuals, not its saved target.
        members=[dict(id=i,name=prod_name) for i in ['0060444','p2']]
        assert call('/api/product-groups',dict(id=group_ids['p2'],name=group_names['p2'],members=members))[0]==200
        assert call(query,period)[1]['items']==[september]
        assert upload([row('2026/8/10',9,product='p2',channel='京东（SO）'),row('2026/8/10',2,channel='京东（SO）',first='线上'),row('2026/8/10',100,product='unassigned'),row('2026/8/10',200,channel='SO'),row('2026/8/10',300,channel='SI')])[0]==200
        special=call(query,dict(start_month='2026-08',end_month='2026-08'))[1]['items'][0]
        assert special['records']==2 and special['metrics']['net_valid_quantity']=='11',special
        assert [(c['name'],c['records']) for c in special['channels']]==[('京东（SO）',2),('SO',2),('SI',0)]
        updated=call('/api/targets?month=2026-09')[1]['items']
        assert len(updated)==2 and updated[1]['channel_level2']=='米家' and updated[1]['targets']['net_valid_quantity'] is None
        assert upload_targets([['米家',group_names['p2'],'99','10','11','12']])[0]==200
        revised=call('/api/targets/preview',dict(month='2026-09'))[1]['items'][0]
        q=next(ch for ch in revised['channels'] if ch['name']=='米家')['metrics']['net_valid_quantity']
        assert q['target']=='99' and q['current']=='16',q
        assert call(f"/api/product-groups/{group_ids['p2']}/delete",dict(confirm,group_name=group_names['p2']))[0]==204
        assert call('/api/targets?month=2026-09')[1]['available_months']==[]
        assert call('/api/targets/preview',dict(month='2027-01'))[1]['status']=='empty'
        print('PASS: monthly targets, live membership, confirmation and cross-month deletion')
        for amount in ['1.001','1.000000000000000000000000000001','1e-40','10000000000000000.00']:
            assert upload([row('2026/9/12',1,amount)])[0]==400,amount
        assert upload([row('2026/9/13',1,'1.230000000000000000000000000000'),row('2026/9/14',1,'1e2')])[0]==200
        # Exercise the raised limit with a real file larger than the former 10MiB limit.
        big=row('2026/9/12',product='large-file-product'); big[8]='x'*(11*1024*1024)
        status,result=upload([big]); assert status==200,(status,result)
        assert result['imported_records']==1
        status,result=upload([row('2026/12/1'),row('2026/12/1',99)])
        assert status==200 and result['imported_records']==2,(status,result)
        if os.environ.get("BI_TEST_LARGE"):
            sample=row('2026/12/1',99)
            sample[3]='x'*900
            started=time.monotonic()
            status,result=upload([sample]*96000,'overwrite')
            assert status==200 and result['imported_records']==96000 and result['deleted_records']==2,(status,result)
            print("PASS: 96,000 rows overwrite, %.2fs" % (time.monotonic()-started))
        # Reject over-limit requests before reading the declared body.
        status,result=call('/api/import',b'',headers={'Content-Type':'multipart/form-data; boundary=x','Content-Length':str(100*1024*1024+128*1024+1)})
        assert status==413,(status,result)
        assert call('/api/auth/logout',{})[0]==200
        assert call('/api/overview')[0]==401
        print('PASS: auth/origin/operator permissions; CSV encodings/dates/precision; append conflicts; atomic overwrite; overview; analysis comparisons/leap years; monthly channel zero fill; logout')
    except Exception:
        log.flush();log.seek(0); print(log.read()); raise
    finally: proc.terminate(); proc.wait(timeout=15); log.close()
