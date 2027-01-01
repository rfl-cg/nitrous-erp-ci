#!/usr/bin/env python3
# Gera os extratos SINTÉTICOS da Getnet (layout V10, 400 posições) usados nos testes. Sem dado de cliente: estabelecimento, NSU, cartão
# e contas são inventados. Posições conforme o layout oficial V10 (ver a lista de fontes em getnet.go). Rode: python3 gerar.py
# Valores em centavos com 12 dígitos; datas DDMMAAAA.
import os

EST = "000000123456789"  # 15 posições
def n(v, t): return str(v).rjust(t, "0")
def a(v, t): return str(v).ljust(t)[:t]
def cent(reais): return n(round(reais * 100), 12)

def reg(campos):
    l = [" "] * 400
    for (ini, fim), v in campos.items():
        v = str(v)
        assert len(v) == fim - ini + 1, (ini, fim, v)
        l[ini - 1:fim] = list(v)
    return "".join(l)

def header(mov, criacao="17112026"):
    return reg({(1, 1): "0", (2, 9): criacao, (10, 15): "060000", (16, 23): mov, (24, 31): "CEADM100", (32, 46): EST, (47, 60): n(0, 14),
                (61, 80): a("GETNET", 20), (81, 89): n(1, 9), (90, 91): "01", (92, 116): a("Sant. v.10 400 bytes", 25)})

def trailer(linhas): return reg({(1, 1): "9", (2, 10): n(len(linhas) + 1, 9)})

def rv(numero, prod, status, parcela, total, data_rv, pag, bruto, liq, credito=None, encargos=0.0, op=0, orig="", sinal="+", conta="0001234567"):
    return reg({(1, 1): "1", (2, 16): EST, (17, 18): prod, (19, 21): "   ", (22, 30): n(numero, 9), (31, 38): data_rv, (39, 46): pag,
                (47, 49): "033", (50, 55): n(1234, 6), (56, 66): n(conta, 11), (67, 75): n(1, 9), (76, 84): n(0, 9), (85, 96): cent(bruto),
                (97, 108): cent(liq), (109, 120): cent(0), (121, 132): cent(bruto - liq), (133, 144): cent(0),
                (145, 156): cent(liq if credito is None else credito), (157, 168): cent(encargos), (169, 170): status,
                (171, 172): n(parcela, 2), (173, 174): n(total, 2), (175, 189): EST, (190, 204): n(op, 15), (205, 212): orig or "        ",
                (213, 224): cent(0), (225, 236): cent(0), (237, 254): n(0, 18), (255, 266): cent(0), (267, 281): n(0, 15), (282, 284): "986",
                (285, 285): " ", (286, 286): sinal, (287, 288): "CC", (289, 308): n(0, 20)})

def cv(numero_rv, nsu, data, hora, cartao, valor, total, parcela, pag, aut, mdr, order="", term="TERM0001"):
    c = {(1, 1): "2", (2, 16): EST, (17, 25): n(numero_rv, 9), (26, 37): n(nsu, 12), (38, 45): data, (46, 51): hora, (52, 70): a(cartao, 19),
         (71, 82): cent(valor), (83, 94): cent(0), (95, 106): cent(0), (107, 108): n(total, 2), (109, 110): n(parcela, 2), (111, 122): cent(valor),
         (123, 130): pag, (131, 140): a(aut, 10), (141, 143): "   ", (144, 144): "C", (145, 159): EST, (160, 167): a(term, 8), (168, 170): "986",
         (171, 171): "N", (172, 172): "+", (173, 175): "   ", (176, 187): cent(mdr)}
    if order:
        c[(188, 189)] = "02"
        c[(190, 231)] = a("TID" + str(nsu), 42)
        c[(232, 267)] = a(order, 36)
    return reg(c)

def ajuste(rv_aj, data_rv, pag, ident, sinal, valor, motivo, nsu, data_tx, cartao="4111********1111"):
    return reg({(1, 1): "3", (2, 16): EST, (17, 25): n(rv_aj, 9), (26, 33): data_rv, (34, 41): pag, (42, 61): n(ident, 20), (62, 62): " ", (63, 63): sinal,
                (64, 75): cent(valor), (76, 77): motivo, (78, 85): "        ", (86, 104): a(cartao, 19), (105, 113): n(rv_aj, 9), (114, 125): n(nsu, 12),
                (126, 133): data_tx, (134, 135): "PG", (136, 143): "TERM0001", (144, 151): pag, (152, 154): "986", (155, 166): cent(0)})

def antecipacao(op, oper, cred, bruto, taxa, liq):
    return reg({(1, 1): "4", (2, 16): EST, (17, 24): oper, (25, 32): cred, (33, 47): n(op, 15), (48, 59): cent(bruto), (60, 71): cent(taxa), (72, 83): cent(liq),
                (84, 94): n(0, 11), (95, 109): EST, (110, 112): "033", (113, 118): n(1234, 6), (119, 129): n(1234567, 11), (130, 132): "POR", (133, 134): "AC",
                (135, 136): "CC", (137, 156): n(0, 20)})

def grava(nome, mov, linhas):
    corpo = [header(mov)] + linhas
    corpo.append(trailer(corpo))
    assert all(len(l) == 400 for l in corpo), nome
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), nome), "w", newline="\n") as f:
        f.write("\n".join(corpo) + "\n")

# 1) Vendas (PF, arquivo analítico): à vista, parcelado 3x (um RV por parcela, mesmo número), débito, e-commerce e a venda que será cancelada.
pf = [
    rv(100001, "SV", "PF", 1, 1, "17112026", "16122026", 100.00, 98.00),
    cv(100001, 100001, "16112026", "101500", "4111********1111", 100.00, 1, 1, "16122026", "A10001", 2.00, order="PED-1001"),
    rv(100002, "SM", "PF", 1, 3, "17112026", "16122026", 100.00, 97.00),
    cv(100002, 100002, "16112026", "102000", "5111********2222", 100.00, 3, 1, "16122026", "A10002", 3.00),
    rv(100002, "SM", "PF", 2, 3, "17112026", "15012027", 100.00, 97.00),
    cv(100002, 100002, "16112026", "102000", "5111********2222", 100.00, 3, 2, "15012027", "A10002", 3.00),
    rv(100002, "SM", "PF", 3, 3, "17112026", "16022027", 100.00, 97.00),
    cv(100002, 100002, "16112026", "102000", "5111********2222", 100.00, 3, 3, "16022027", "A10002", 3.00),
    rv(100003, "SV", "PF", 1, 1, "17112026", "16122026", 120.00, 117.60),
    cv(100003, 100003, "16112026", "103000", "4111********3333", 120.00, 1, 1, "16122026", "A10003", 2.40),
    rv(200001, "SE", "PF", 1, 1, "17112026", "18112026", 50.00, 49.50),
    cv(200001, 200001, "16112026", "104000", "4000********4444", 50.00, 1, 1, "18112026", "A20001", 0.50),
]
grava("extrato-vendas.txt", "17112026", pf)

# 2) Pagamento analítico (PG com os CVs): paga a parcela 1 do RV 100001 e do 100002.
pg = [
    rv(100001, "SV", "PG", 1, 1, "17112026", "16122026", 100.00, 98.00),
    cv(100001, 100001, "16112026", "101500", "4111********1111", 100.00, 1, 1, "16122026", "A10001", 2.00),
    rv(100002, "SM", "PG", 1, 3, "17112026", "16122026", 100.00, 97.00),
    cv(100002, 100002, "16112026", "102000", "5111********2222", 100.00, 3, 1, "16122026", "A10002", 3.00),
]
grava("extrato-pagamento-analitico.txt", "16122026", pg)

# 3) Arquivo consolidado (sem CVs no pagamento): paga o RV 100001 e a 1ª parcela do 100002; a 2ª parcela do 100002 é antecipada (AC) com
# custo de 1,20 e operação 777 (tipo 4).
cons = [
    rv(100001, "SV", "PG", 1, 1, "17112026", "16122026", 100.00, 98.00),
    rv(100002, "SM", "PG", 1, 3, "17112026", "16122026", 100.00, 97.00),
    rv(100002, "SM", "AC", 2, 3, "17112026", "17122026", 100.00, 97.00, encargos=1.20, op=777, orig="15012027"),
    antecipacao(777, "17122026", "17122026", 97.00, 1.20, 95.80),
]
grava("extrato-consolidado.txt", "16122026", cons)

# 4) Ajustes: cancelamento da venda 100003 (120,00), chargeback do débito 200001 e a reversão dele; RV de ajuste (débito) no pagamento.
aj = [
    rv(300001, "SV", "PG", 1, 1, "17122026", "17122026", 170.00, 170.00, sinal="-"),
    ajuste(300001, "17122026", "17122026", 9001, "-", 120.00, "03", 100003, "16112026", cartao="4111********3333"),
    ajuste(300001, "17122026", "17122026", 9002, "-", 50.00, "04", 200001, "16112026", cartao="4000********4444"),
    ajuste(300001, "18122026", "18122026", 9003, "+", 50.00, "16", 200001, "16112026", cartao="4000********4444"),
]
grava("extrato-ajustes.txt", "17122026", aj)

# 5) Um RV com vendas em arquivos diferentes (RV 400001, 2x, 150,00 no total): o arquivo A traz a venda 300001 (100,00), o B a 300002
# (50,00) e o AC antecipa a parcela 2 do RV inteiro com custo de 3,00 (operação 888). Cada venda leva a sua fatia: 2,00 e 1,00.
def plano(nsu, valor, mdr, bruto_rv, liq_rv):
    out = []
    for k, pag in ((1, "16122026"), (2, "15012027")):
        out.append(rv(400001, "SV", "PF", k, 2, "17112026", pag, bruto_rv, liq_rv))
        out.append(cv(400001, nsu, "16112026", "110000", "4111********5555", valor, 2, k, pag, "A3000" + str(nsu)[-1], mdr))
    return out
grava("extrato-rv-dividido-a.txt", "17112026", plano(300001, 100.00, 2.00, 150.00, 147.00))
grava("extrato-rv-dividido-b.txt", "17112026", plano(300002, 50.00, 1.00, 150.00, 147.00))
grava("extrato-rv-dividido-ac.txt", "15012027", [rv(400001, "SV", "AC", 2, 2, "17112026", "20122026", 150.00, 147.00, encargos=3.00, op=888, orig="15012027")])
