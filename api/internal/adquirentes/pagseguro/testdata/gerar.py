#!/usr/bin/env python3
"""Gera os extratos sintéticos do PagBank (EDI 3.01, JSON da API) usados pelos testes Go e pelo E2E.

Campos e códigos conforme o layout de especificação do Extrato Eletrônico EDI 3.01.00 (ver o pacote pagseguro). Nada aqui vem de
conta real: estabelecimento 126984538 e códigos inventados. Os valores fecham entre os arquivos:
  vendas de 16/11/2026 (transacional), pagamento de 16/12/2026 (financeiro e cashout), antecipação de 17/11/2026,
  ajustes de 17/12/2026, saque do saldo de 18/12/2026.
Uso: python3 gerar.py   (grava os .json ao lado; fim de linha LF)
"""
import json, os

AQUI = os.path.dirname(os.path.abspath(__file__))
EC = "126984538"


def reg(**k):
    return {kk: vv for kk, vv in k.items() if vv is not None}


def venda(cod, ped, total, liq, taxa, bandeira, prazo, plano, parcela, qtd, previsao, meio="3", autoriz="941032", nsu="052908999403", **extra):
    r = dict(movimento_api_codigo="MOV-%s-%s" % (cod, parcela), tipo_registro="1", estabelecimento=EC,
             data_inicial_transacao="2026-11-16", hora_inicial_transacao="10:15:04", data_venda_ajuste="2026-11-16", hora_venda_ajuste="10:16:11",
             tipo_evento="1", tipo_transacao="1", codigo_transacao=cod, codigo_venda=ped, valor_total_transacao=total, valor_parcela=liq,
             pagamento_prazo=prazo, plano=plano, parcela=parcela, quantidade_parcelas=qtd, data_prevista_pagamento=previsao,
             valor_original_transacao=total, taxa_intermediacao=taxa, tarifa_intermediacao=0, valor_liquido_transacao=round(total - taxa, 2),
             status_pagamento="1", meio_pagamento=meio, instituicao_financeira=bandeira, canal_entrada="ME", leitor="51", meio_captura="1",
             nsu=nsu, cartao_bin="520048", cartao_holder="3917", codigo_autorizacao=autoriz, numero_serie_leitor="J9D109422066",
             codigo_ur="UR-" + bandeira, arranjo_ur="CREDIT_" + bandeira)
    r.update(extra)
    return r


T1, T2, T3, T4, T5 = "AA000000000000000000000000000001", "AA000000000000000000000000000002", "AA000000000000000000000000000003", "AA000000000000000000000000000004", "AA000000000000000000000000000005"


def transacional():
    d = [venda(T1, "PED-1001", 100.0, 97.5, 2.5, "VISA", "M", "1", "1", "1", "2026-12-16", autoriz="A10001", nsu="000000000001"),
         venda(T3, "PED-1003", 50.0, 49.5, 0.5, "VISA", "U", "1", "1", "0", "2026-11-17", meio="8", autoriz="A10003", nsu="000000000003"),
         venda(T4, "PED-1004", 150.0, 145.5, 4.5, "ELO", "U", "30", "1", "3", "2026-12-16", autoriz="A10004", nsu="000000000004"),
         venda(T5, "PED-1005", 200.0, 195.0, 5.0, "ELO", "M", "1", "1", "1", "2026-12-20", autoriz="A10005", nsu="000000000005")]
    for n, prev in ((1, "2026-12-16"), (2, "2027-01-15"), (3, "2027-02-14")):
        d.append(venda(T2, "PED-1002", 300.0, 96.5, 10.5, "MASTERCARD", "M", "3", str(n), "3", prev, autoriz="A10002", nsu="000000000002"))
    d.append(venda("BB000000000000000000000000000001", "PIX-1", 80.0, 79.2, 0.8, "BACEN", "U", "0", "1", "1", "2026-11-16", meio="11"))
    d.append(venda("BB000000000000000000000000000002", "SPLIT-1", 60.0, 58.0, 2.0, "VISA", "U", "1", "1", "1", "2026-11-17", tipo_transacao="13"))
    return {"detalhes": d, "pagination": {"elements": len(d), "totalPages": 1, "page": 1, "totalElements": len(d)}}


def pagto(cod, ped, total, liq, taxa, bandeira, prazo, plano, parcela, qtd, previsao, mov, cashout, **extra):
    r = venda(cod, ped, total, liq, taxa, bandeira, prazo, plano, parcela, qtd, previsao, **extra)
    r["movimento_api_codigo"] = "FIN-%s-%s-%s" % (cod, parcela, mov)
    r["data_movimentacao"] = mov
    r["data_venda_ajuste"] = mov
    r["codigo_cashout"] = cashout
    for k in ("nsu_x",):
        r.pop(k, None)
    return r


def financeiro():
    mov, co = "2026-12-16", "CO-20261216"
    d = [pagto(T1, "PED-1001", 100.0, 97.5, 2.5, "VISA", "M", "1", "1", "1", "2026-12-16", mov, co, autoriz="A10001", nsu="000000000001"),
         pagto(T2, "PED-1002", 300.0, 96.5, 10.5, "MASTERCARD", "M", "3", "1", "3", "2026-12-16", mov, co, autoriz="A10002", nsu="000000000002"),
         pagto(T4, "PED-1004", 150.0, 145.5, 4.5, "ELO", "U", "30", "1", "3", "2026-12-16", mov, co, autoriz="A10004", nsu="000000000004"),
         {"tipo_evento": 8, "estabelecimento": EC, "data_movimentacao": mov, "valor_saldo": 0}]
    return {"detalhes": d, "pagination": {"elements": len(d), "totalPages": 1, "page": 1, "totalElements": len(d)}}


def cashout(cod, ur, arr, valor, tipo="Banco", **extra):
    r = dict(tipo_registro="4", estabelecimento=EC, data_cashout="2026-12-16", codigo_ur=ur, codigo_cashout=cod, arranjo_pagamento=arr, valor_cashout=valor, tipo_cashout=tipo)
    if tipo == "Banco":
        r.update(cod_banco="341", banco_agencia="1234", conta_banco="56789-0")
    r.update(extra)
    return r


def cashouts():
    d = [cashout("CO-20261216", "UR-VISA", "CREDIT_VISA", 97.5), cashout("CO-20261216", "UR-MASTERCARD", "CREDIT_MASTERCARD", 96.5), cashout("CO-20261216", "UR-ELO", "CREDIT_ELO", 145.5)]
    return {"detalhes": d}


def antecipacao():
    r = pagto(T5, "PED-1005", 200.0, 195.0, 5.0, "ELO", "A", "1", "1", "1", "2026-12-20", "2026-11-17", "CO-20261117", autoriz="A10005", nsu="000000000005")
    r.update(taxa_antecipacao=3.9, valor_liquido_antecipacao=191.1, status_pagamento="4")
    c = cashout("CO-20261117", "UR-ELO", "CREDIT_ELO", 191.1, data_cashout="2026-11-17")
    return {"detalhes": [r, c]}


def ajustes():
    mov = "2026-12-17"

    def adj(cod, ped, ev, total, bandeira, meio="3", **k):
        r = venda(cod, ped, total, total, 0, bandeira, "U", "1", "1", "1", mov, meio=meio)
        r.update(movimento_api_codigo="ADJ-%s-%s" % (cod, ev), tipo_evento=str(ev), data_venda_ajuste=mov, hora_venda_ajuste="09:00:00")
        r.update(k)
        return r
    d = [adj(T3, "PED-1003", 6, 50.0, "VISA", "8"),
         adj(T2, "PED-1002", 6, 100.0, "MASTERCARD"),
         adj(T1, "PED-1001", 5, 100.0, "VISA"),
         adj(T3, "PED-1003", 26, 0, "VISA", "8", valor_parcela=1.0, data_movimentacao=mov, valor_total_transacao=0, valor_original_transacao=50.0)]
    return {"detalhes": d}


def saque():
    r = dict(movimento_api_codigo="FIN-SAQUE-1", tipo_registro="1", estabelecimento=EC, data_inicial_transacao="2026-12-18", hora_inicial_transacao="08:00:00",
             data_venda_ajuste="2026-12-18", hora_venda_ajuste="08:00:01", tipo_evento="4", tipo_transacao="4", valor_total_transacao=245.0, valor_parcela=245.0,
             pagamento_prazo="U", plano="1", parcela="0", quantidade_parcelas="1", data_movimentacao="2026-12-18", meio_pagamento="0",
             cod_banco="341", banco_agencia="1234", conta_banco="56789-0")
    c = cashout("CO-20261218", "UR-VISA", "CREDIT_VISA", 245.0, tipo="Saldo Carteira", data_cashout="2026-12-18")
    return {"detalhes": [r, c]}


for nome, f in (("transacional", transacional), ("financeiro", financeiro), ("cashouts", cashouts), ("antecipacao", antecipacao), ("ajustes", ajustes), ("saque", saque)):
    with open(os.path.join(AQUI, nome + ".json"), "w", newline="\n") as fh:
        json.dump(f(), fh, ensure_ascii=False, indent=1)
        fh.write("\n")
