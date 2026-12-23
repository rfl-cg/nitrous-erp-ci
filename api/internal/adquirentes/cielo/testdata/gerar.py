# Uso: python3 -I gerar.py .   (dentro de testdata/; regrava os extratos sintéticos a partir do layout 15 da Cielo)
import sys
# Gerador dos extratos SINTÉTICOS da Cielo (layout 15) para os testes: nenhum dado de cliente.
def reg(n):
    return [' '] * n
def put(r, ini, fim, v, num=False):
    w = fim - ini + 1
    v = str(v)
    v = v.rjust(w, '0') if num else v.ljust(w)
    assert len(v) == w, (ini, fim, v)
    r[ini-1:fim] = list(v)
def money(r, sinal, ini, fim, cents, neg=False):
    put(r, sinal, sinal, '-' if neg else '+')
    put(r, ini, fim, cents, True)
def header(tipo, ini, fim, seq):
    r = reg(250)
    put(r, 1, 1, '0'); put(r, 2, 11, '1234567890', True)
    put(r, 12, 19, fim); put(r, 20, 27, ini); put(r, 28, 35, fim); put(r, 36, 42, seq, True)
    put(r, 43, 47, 'CIELO'); put(r, 48, 49, tipo, True); put(r, 50, 50, 'I'); put(r, 71, 73, '015')
    return ''.join(r)
def chave_ur(bandeira, lanc, data, n):
    return f"UR{bandeira}{lanc}{data}{n:04d}".ljust(100)
def D(bandeira, liqui, status, bruto, taxa, liquido, lanc, urk, datapag, qtd, banco='0341', ag='01234', conta='00000000000000056789', dig='1', neg=False):
    r = reg(400)
    put(r,1,1,'D'); put(r,2,11,'1234567890',True)
    for a,b in ((12,25),(26,39),(40,53)): put(r,a,b,'11222333000181')
    put(r,54,56,bandeira,True); put(r,57,59,liqui,True); put(r,60,69,'1234567890',True); put(r,70,71,status,True)
    money(r,72,73,85,bruto,neg); money(r,86,87,99,taxa,neg); money(r,100,101,113,liquido,neg)
    put(r,114,117,banco,True); put(r,118,122,ag,True); put(r,123,142,conta); put(r,143,143,dig)
    put(r,144,149,qtd,True); put(r,150,151,lanc,True); put(r,152,251,urk)
    put(r,252,253,'00'); put(r,268,275,datapag); put(r,276,283,'01011001'); put(r,284,291,datapag)
    put(r,292,301,'1234567890',True); put(r,302,302,'N'); put(r,303,303,'N'); put(r,304,304,'N')
    return ''.join(r)
def E(bandeira, liqui, parcela, plano, aut, lanc, urk, chave, forma, bin6, ult4, nsu, pedido, total, bruto, liquido, tarifa, mdr, rapido,
      hora, autdata, capdata, movdata, lote, original='', venc='', tipo_trans='', orig_lanc='00', neg=False, terminal='00012345', tipo_ajuste=''):
    r = reg(760)
    put(r,1,1,'E'); put(r,2,11,'1234567890',True); put(r,12,14,bandeira,True); put(r,15,17,liqui,True)
    put(r,18,19,parcela,True); put(r,20,21,plano,True); put(r,22,27,aut); put(r,28,29,lanc,True)
    put(r,30,129,urk); put(r,130,151,chave,True); put(r,156,158,forma,True)
    for p in (159,160,161,162,163,164,165): put(r,p,p,'N')
    put(r,166,171,bin6,True); put(r,172,175,ult4,True); put(r,176,181,nsu,True); put(r,182,191,0,True); put(r,212,231,pedido)
    money(r,247,248,260,total); money(r,261,262,274,bruto,neg); money(r,275,276,288,liquido,neg)
    money(r,289,290,302,tarifa); money(r,303,304,316,0); money(r,317,318,330,0); money(r,331,332,344,mdr); money(r,345,346,358,rapido)
    money(r,359,360,372,0); money(r,373,374,386,0); money(r,387,388,400,0); money(r,401,402,414,0); money(r,415,416,428,0)
    money(r,429,430,442,tarifa); money(r,443,444,456,0); money(r,457,458,470,0)
    put(r,471,476,hora,True); put(r,477,478,'01'); put(r,479,492,'11222333000181',True); put(r,493,495,bandeira,True)
    put(r,496,510,chave[-15:],True)
    put(r,541,543,'001',True); put(r,544,551,terminal, True); put(r,552,553,orig_lanc,True)
    put(r,554,556,tipo_trans, True) if tipo_trans else None
    put(r,566,573,autdata); put(r,574,581,capdata); put(r,582,589,movdata); put(r,590,597,movdata); put(r,598,604,lote,True)
    put(r,605,626,original,True) if original else None
    put(r,630,637,venc or '01011001')
    put(r,648,649,'01'); put(r,650,650,'N'); put(r,651,651,'N'); put(r,652,652,'N')
    put(r,653,656,'0341',True); put(r,657,661,'01234',True); put(r,662,681,'00000000000000056789'); put(r,682,682,'1')
    return ''.join(r)
def trailer(linhas):
    qe = sum(1 for l in linhas if l[0]=='E'); meio = len(linhas)
    liq = 0
    r = reg(250)
    put(r,1,1,'9'); put(r,2,12,meio,True); put(r,13,13,'+'); put(r,14,30,0,True); put(r,31,41,qe,True)
    put(r,42,42,'+'); put(r,43,59,0,True); put(r,60,60,'+'); put(r,61,77,0,True); put(r,78,78,'+'); put(r,79,95,0,True)
    return ''.join(r)
def arquivo(nome, tipo, ini, fim, seq, corpo):
    linhas = corpo
    txt = '\r\n'.join([header(tipo, ini, fim, seq)] + linhas + [trailer(linhas)]) + '\r\n'
    open(nome, 'w', encoding='latin-1', newline='').write(txt)

def k(n): return f"20261116{n:014d}"      # chave de 22 posições (data da captura + sequência)
# Vendas (captura em 16/11/2026): à vista Visa 100,00 (MDR 2%), parcelada 3x Mastercard 300,00 (MDR 3,5%), débito Elo 50,00 (MDR 1%)
VISTA, PARC, DEB = k(1), k(2), k(3)
def vendas(ur_datas, status_pago=False):
    pass

out = sys.argv[1]
# ---- 03: captura/previsão ----
u_v = chave_ur('001','02','20261216',1); u_p1 = chave_ur('002','03','20261216',2); u_p2 = chave_ur('002','03','20270115',3); u_p3 = chave_ur('002','03','20270215',4); u_d = chave_ur('007','01','20261117',5)
corpo = [
 D('001','002','00',10000,200,9800,'02',u_v,'16122026',1),
 D('002','002','00',10000,350,9650,'03',u_p1,'16122026',1),
 D('002','002','00',10000,350,9650,'03',u_p2,'15012027',1),
 D('002','002','00',10000,350,9650,'03',u_p3,'15022027',1),
 D('007','001','00',5000,50,4950,'01',u_d,'17112026',1),
 E('001','002',0,1,'A10001','02',u_v,VISTA,'040','411111','1111',101,'PED-1001',10000,10000,9800,200,200,0,'101500','16112026','16112026','16112026',1,tipo_trans='002'),
 E('002','002',1,3,'A10002','03',u_p1,PARC,'012','522222','2222',102,'PED-1002',30000,10000,9650,350,350,0,'110000','16112026','16112026','16112026',1,tipo_trans='003'),
 E('002','002',2,3,'A10002','03',u_p2,PARC,'012','522222','2222',102,'PED-1002',30000,10000,9650,350,350,0,'110000','16112026','16112026','16112026',1,tipo_trans='003'),
 E('002','002',3,3,'A10002','03',u_p3,PARC,'012','522222','2222',102,'PED-1002',30000,10000,9650,350,350,0,'110000','16112026','16112026','16112026',1,tipo_trans='003'),
 E('007','001',0,1,'A10003','01',u_d,DEB,'071','636368','3333',103,'',5000,5000,4950,50,50,0,'113000','16112026','16112026','16112026',2,tipo_trans='001'),
]
arquivo(out+'/captura-03.txt','03','20261116','20261116',1,corpo)
# ---- 04: liquidação/pagamento (débito pago em 17/11, à vista e 1ª parcela pagas em 16/12/2026) ----
corpo = [
 D('007','001','04',5000,50,4950,'01',u_d,'17112026',1),
 D('001','002','04',10000,200,9800,'02',u_v,'16122026',1),
 D('002','002','04',10000,350,9650,'03',u_p1,'16122026',1),
 E('007','001',0,1,'A10003','01',u_d,DEB,'071','636368','3333',103,'',5000,5000,4950,50,50,0,'113000','16112026','16112026','16112026',2,venc='17112026',tipo_trans='001'),
 E('001','002',0,1,'A10001','02',u_v,VISTA,'040','411111','1111',101,'PED-1001',10000,10000,9800,200,200,0,'101500','16112026','16112026','16112026',1,venc='16122026',tipo_trans='002'),
 E('002','002',1,3,'A10002','03',u_p1,PARC,'012','522222','2222',102,'PED-1002',30000,10000,9650,350,350,0,'110000','16112026','16112026','16112026',1,venc='16122026',tipo_trans='003'),
]
arquivo(out+'/liquidacao-04.txt','04','20261217','20261217',2,corpo)
# ---- 04: ajustes (cancelamento do débito, chargeback e reembolso da venda à vista) ----
CAN, CB, CBR = k(11), k(12), k(13)
u_c = chave_ur('007','06','20261118',6); u_cb = chave_ur('001','08','20261220',7); u_cbr = chave_ur('001','09','20261230',8)
corpo = [
 D('007','001','04',5000,50,4950,'06',u_c,'18112026',1,neg=True),
 D('001','002','04',10000,200,9800,'08',u_cb,'20122026',1,neg=True),
 D('001','002','04',10000,200,9800,'09',u_cbr,'30122026',1),
 E('007','001',0,0,'A10003','06',u_c,CAN,'071','636368','3333',103,'',0,5000,4950,50,50,0,'090000','18112026','18112026','18112026',3,original=DEB,neg=True,tipo_ajuste='0001'),
 E('001','002',0,0,'A10001','08',u_cb,CB,'040','411111','1111',101,'',0,10000,9800,200,200,0,'090000','20122026','20122026','20122026',4,original=VISTA,neg=True),
 E('001','002',0,0,'A10001','09',u_cbr,CBR,'040','411111','1111',101,'',0,10000,9800,200,200,0,'090000','30122026','30122026','30122026',5,original=VISTA),
]
arquivo(out+'/ajustes-04.txt','04','20261220','20261230',3,corpo)
# ---- 04: antecipação da 2ª parcela (crédito de antecipação em 18/11/2026; vencimento original 15/01/2027) ----
u_a = chave_ur('002','98','20261118',9)
corpo = [
 D('002','002','04',10000,520,9480,'98',u_a,'18112026',1),
 E('002','002',2,3,'A10002','98',u_a,PARC,'012','522222','2222',102,'PED-1002',30000,10000,9480,520,350,0,'110000','16112026','16112026','16112026',1,venc='15012027',tipo_trans='003',orig_lanc='03'),
]
arquivo(out+'/antecipacao-04.txt','04','20261118','20261118',4,corpo)
print('ok')
