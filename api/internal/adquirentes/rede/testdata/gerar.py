#!/usr/bin/env python3
"""Gera os extratos sintéticos da Rede (EEVC V2.01, EEVD V1.04, EEFI 3.01) usados pelos testes Go e pelo E2E.

Posições conforme as especificações técnicas do Extrato Eletrônico da Rede (ver o pacote rede). Nada aqui vem de arquivo real: os
números são inventados (cartões de teste, PV 123456) e os valores fecham entre os três arquivos:
  vendas de 16/11/2026, crédito em 16/12/2026 (crédito) e 17/11/2026 (débito), EEFI de 15/12/2026.
Uso: python3 gerar.py   (grava os .txt ao lado; fim de linha LF, como o git guarda)
"""
import os

AQUI = os.path.dirname(os.path.abspath(__file__))


class Reg:
    """Registro de posição fixa: preenche com brancos e grava os campos nas posições do manual (base 1, inclusivas)."""

    def __init__(self, tam):
        self.b = bytearray(b" " * tam)

    def alfa(self, ini, fim, v):
        t = str(v)[: fim - ini + 1].ljust(fim - ini + 1)
        self.b[ini - 1 : fim] = t.encode("ascii")
        return self

    def num(self, ini, fim, v):
        t = str(v).rjust(fim - ini + 1, "0")
        assert len(t) == fim - ini + 1, (ini, fim, v)
        self.b[ini - 1 : fim] = t.encode("ascii")
        return self

    def din(self, ini, fim, reais):  # 9(13)V99
        return self.num(ini, fim, int(round(float(reais) * 100)))

    def __str__(self):
        return self.b.decode("ascii")


def grava(nome, linhas):
    with open(os.path.join(AQUI, nome), "w", newline="\n") as f:
        f.write("\n".join(linhas) + "\n")


PV = 123456
EMP = "LOJA TESTE NITROUS"


# ---------------------------------------------------------------- EEVC
def eevc(nome="eevc-credito.txt", so_rateio=False):
    L = []
    L.append(str(Reg(121).alfa(1, 3, "002").num(4, 11, 17112026).alfa(12, 19, "Rede").alfa(20, 49, "Extrato Eletronico de Vendas").alfa(50, 71, EMP)
                 .num(72, 77, 1).num(78, 86, PV).alfa(87, 101, "Diario").alfa(102, 121, "V2.01 - 09/06 - EEVC")))
    L.append(str(Reg(34).alfa(1, 3, "004").num(4, 12, PV).alfa(13, 34, EMP)))

    def rv(tipo, rvn, bruto, desc, liq, credito, bandeira):
        return str(Reg(137).alfa(1, 3, tipo).num(4, 12, PV).num(13, 21, rvn).num(22, 24, 341).num(25, 29, 1234).num(30, 40, 56789).num(41, 48, 16112026)
                   .num(49, 53, 1).din(54, 68, bruto).din(69, 83, 0).din(84, 98, 0).din(99, 113, desc).din(114, 128, liq).num(129, 136, credito).alfa(137, 137, bandeira))

    def cv008(rvn, nsu, bruto, desc, liq, status, aut, hora, ref, cartao, term, bandeira):
        return str(Reg(230).alfa(1, 3, "008").num(4, 12, PV).num(13, 21, rvn).num(22, 29, 16112026).num(30, 37, 0).din(38, 52, bruto).din(53, 67, 0)
                   .alfa(68, 83, cartao).alfa(84, 86, status).num(87, 98, nsu).alfa(99, 111, ref).din(112, 126, desc).alfa(127, 132, aut).num(133, 138, hora)
                   .alfa(203, 203, "2").din(204, 218, liq).alfa(219, 226, term).alfa(227, 229, "BRA").alfa(230, 230, bandeira))

    def cv012(rvn, nsu, n, bruto, desc, liq, liq1, liqn, aut, hora, ref, cartao, term, bandeira):
        return str(Reg(262).alfa(1, 3, "012").num(4, 12, PV).num(13, 21, rvn).num(22, 29, 16112026).num(30, 37, 0).din(38, 52, bruto).din(53, 67, 0)
                   .alfa(68, 83, cartao).alfa(84, 86, "0").num(87, 88, n).num(89, 100, nsu).alfa(101, 113, ref).din(114, 128, desc).alfa(129, 134, aut).num(135, 140, hora)
                   .alfa(205, 205, "2").din(206, 220, liq).din(221, 235, liq1).din(236, 250, liqn).alfa(251, 258, term).alfa(259, 261, "BRA").alfa(262, 262, bandeira))

    def parc(rvn, n, bruto, desc, liq, credito):
        return str(Reg(92).alfa(1, 3, "014").num(4, 12, PV).num(13, 21, rvn).num(22, 29, 16112026).num(38, 39, n).din(40, 54, bruto).din(55, 69, desc).din(70, 84, liq).num(85, 92, credito))

    def cv_ec(tipo, rvn, nsu, bruto, aut, tid, pedido, cartao):
        return str(Reg(128).alfa(1, 3, tipo).num(4, 12, PV).num(13, 21, rvn).num(22, 29, 16112026).din(30, 44, bruto).alfa(45, 60, cartao).num(61, 72, nsu)
                   .alfa(73, 78, aut).alfa(79, 98, tid).alfa(99, 128, pedido))

    if so_rateio:
        # RV 100006: e-commerce (Elo) com três vendas (33,33 + 33,33 + 33,34): o desconto de 1,00 do RV sobra em centavos, que ficam com a última
        L.append(rv("006", 100006, 100, 1, 99, 16122026, "E"))
        for i, v in enumerate([33.33, 33.33, 33.34]):
            L.append(cv_ec("034", 100006, 100010 + i, v, "C3000%d" % i, "TID0000000000000001%d" % i, "LOJA-300%d" % i, "636368******000%d" % i))
        n = len(L) + 2
        L.append(str(Reg(174).alfa(1, 3, "026").num(4, 12, PV).din(13, 27, 100)))
        L.append(str(Reg(184).alfa(1, 3, "028").num(4, 7, 1).num(8, 13, n).num(14, 22, PV).din(23, 37, 100)))
        grava(nome, L)
        return
    # RV 100001: crédito à vista (Visa), 1 venda aceita e 1 rejeitada
    L.append(rv("006", 100001, 100, 2, 98, 16122026, "3"))
    L.append(cv008(100001, 100001, 100, 2, 98, "0", "A10001", 101500, "PED-1001", "411111******1111", "TERM0001", "3"))
    L.append(cv008(100001, 100009, 30, 0, 0, "37", "A10009", 101600, "PED-1009", "411111******1111", "TERM0001", "3"))
    # RV 100002: parcelado em 3x sem juros (Mastercard): 100,00 por parcela, taxa de 3,50 em cada
    L.append(rv("010", 100002, 300, 10.5, 289.5, 16122026, "1"))
    L.append(cv012(100002, 100002, 3, 300, 10.5, 289.5, 96.5, 96.5, "A10002", 102000, "PED-1002", "555555******4444", "TERM0001", "1"))
    L.append(parc(100002, 1, 100, 3.5, 96.5, 16122026))
    L.append(parc(100002, 2, 100, 3.5, 96.5, 15012027))
    L.append(parc(100002, 3, 100, 3.5, 96.5, 15022027))
    # RV 100003: e-commerce à vista (Elo), duas vendas sem valor líquido: o desconto do RV (6,00) é rateado
    L.append(rv("006", 100003, 200, 6, 194, 16122026, "E"))
    L.append(cv_ec("034", 100003, 100003, 120, "B20003", "TID00000000000000003", "LOJA-2003", "636368******0001"))
    L.append(cv_ec("034", 100003, 100004, 80, "B20004", "TID00000000000000004", "LOJA-2004", "636368******0002"))
    # RV 100004: e-commerce parcelado em 2x (Visa): uma venda de 200,00, parcelas de 100,00 com desconto de 3,00
    L.append(rv("010", 100004, 200, 6, 194, 16122026, "3"))
    L.append(cv_ec("035", 100004, 100005, 200, "B20005", "TID00000000000000005", "LOJA-2005", "411111******1112"))
    L.append(parc(100004, 1, 100, 3, 97, 16122026))
    L.append(parc(100004, 2, 100, 3, 97, 15012027))
    n = len(L) + 2  # + totalizador da matriz (026) + trailer (028)
    L.append(str(Reg(174).alfa(1, 3, "026").num(4, 12, PV).din(13, 27, 800)))
    L.append(str(Reg(184).alfa(1, 3, "028").num(4, 7, 1).num(8, 13, n).num(14, 22, PV).din(23, 37, 800)))
    grava(nome, L)


# ---------------------------------------------------------------- EEVD (campos separados por vírgula)
def eevd():
    d = lambda reais: str(int(round(float(reais) * 100))).rjust(15, "0")
    L = []
    L.append(",".join(["00", str(PV).rjust(9, "0"), "17112026", "16112026", "Movimentacao diaria - Cartoes de debito", "Rede", EMP, "000001", "Diario", "V1.04 - 07/10 - EEVD"]))
    L.append(",".join(["01", str(PV).rjust(9, "0"), "17112026", "16112026", "000200001", "000001", d(50), d(0.5), d(49.5), "D", "341", "001234", "00000056789", "3"]))
    L.append(",".join(["05", str(PV).rjust(9, "0"), "000200001", "16112026", d(50), d(0.5), d(49.5), "5067******0003", "V", "000000200001", "17112026", "01", "103000", "TERM0002", "02", "00000", d(50), d(0), "3"]))
    L.append(",".join(["05", str(PV).rjust(9, "0"), "000200001", "16112026", d(10), d(0.1), d(9.9), "5067******0004", "V", "000000200002", "17112026", "02", "103100", "TERM0002", "02", "00000", d(10), d(0), "3"]))
    L.append(",".join(["02", str(PV).rjust(9, "0"), "001", "000001", d(50), d(0.5), d(49.5), d(0), d(0), d(0)]))
    L.append(",".join(["03", str(PV).rjust(9, "0"), "001", "000001", d(50), d(0.5), d(49.5), d(0), d(0), d(0)]))
    n = len(L) + 1
    L.append(",".join(["04", str(PV).rjust(9, "0"), "000001", "000001", d(50), d(0.5), d(49.5), d(0), d(0), d(0), str(n).rjust(6, "0")]))
    grava("eevd-debito.txt", L)


# ---------------------------------------------------------------- EEFI
def eefi(nome, credito=True):
    L = []
    L.append(str(Reg(125).alfa(1, 3, "030").num(4, 11, 15122026).alfa(12, 19, "Rede").alfa(20, 53, "Extrato de movimentacao financeira").alfa(54, 75, EMP)
                 .num(76, 81, 1).num(82, 90, PV).alfa(91, 105, "Diario").alfa(106, 125, "3.01 - 09/06 - EEFI")))
    L.append(str(Reg(34).alfa(1, 3, "032").num(4, 12, PV).alfa(13, 34, EMP)))

    def c034(doc, valor, rvn, parcela, status="00", tipo="1", pvorig=PV):
        return str(Reg(140).alfa(1, 3, "034").num(4, 12, PV).num(13, 23, doc).num(24, 31, 16122026).din(32, 46, valor).alfa(47, 47, "C").num(48, 50, 341).num(51, 56, 1234)
                   .num(57, 67, 56789).num(68, 75, 15122026).num(76, 84, rvn).num(85, 92, 16112026).alfa(93, 93, "3").alfa(94, 94, tipo).din(95, 109, valor).din(110, 124, 0)
                   .alfa(125, 129, parcela).alfa(130, 131, status).num(132, 140, pvorig))

    def c036(doc, valor, rvn, parcela):
        return str(Reg(152).alfa(1, 3, "036").num(4, 12, PV).num(13, 23, doc).num(24, 31, 16122026).din(32, 46, valor).alfa(47, 47, "C").num(48, 50, 341).num(51, 56, 1234)
                   .num(57, 67, 56789).num(68, 76, rvn).num(77, 84, 16112026).din(85, 99, 97).num(100, 107, 15012027).alfa(108, 112, parcela).din(113, 127, 100).din(128, 142, 4)
                   .num(143, 151, PV).alfa(152, 152, "3"))

    def t037(valor, antec):
        return str(Reg(94).alfa(1, 3, "037").num(4, 12, PV).num(20, 27, 16122026).din(28, 42, valor).num(44, 46, 341).num(47, 52, 1234).num(53, 63, 56789).num(64, 71, 15122026)
                   .num(72, 79, 16122026 if antec else 0).din(80, 94, antec))

    def d038(doc, motivo, valor, pedido, nsu, datacv=16112026, pvorig=PV):
        return str(Reg(233).alfa(1, 3, "038").num(4, 12, PV).num(13, 23, doc).num(24, 31, 16122026).din(32, 46, valor).alfa(47, 47, "D").num(48, 50, 341).num(51, 56, 1234)
                   .num(57, 67, 56789).num(68, 76, 100001).num(77, 84, 16112026).din(85, 99, 100).num(100, 101, motivo).din(175, 189, pedido).num(205, 213, pvorig)
                   .num(214, 221, datacv).num(222, 233, nsu))

    def n035(motivo, valor, nsu, tipo="N", rvn=100002):
        return str(Reg(250).alfa(1, 3, "035").num(4, 12, PV).num(13, 21, rvn).num(22, 29, 16122026).din(30, 44, valor).alfa(45, 45, "D").num(46, 47, motivo)
                   .num(92, 99, 16112026).num(100, 108, rvn).num(138, 146, PV).din(155, 169, 300).alfa(170, 170, tipo).num(171, 178, 15012027).din(224, 238, valor).num(239, 250, nsu))

    if credito:
        # o dia 16/12/2026: RV 100001 (98,00), 1ª parcela do RV 100002 (96,50) e o RV 100003 do e-commerce (194,00) = depósito de 388,50
        L += [c034(1, 98, 100001, "01/01"), c034(2, 96.5, 100002, "01/03", tipo="2"), c034(3, 194, 100003, "01/01")]
        # o RV 100004 foi antecipado (1ª parcela, 96,00 depois do custo da antecipação)
        L += [c036(4, 96, 100004, "01/02")]
        L += [t037(388.5, 96)]
        L += [str(Reg(233).alfa(1, 3, "038").num(4, 12, PV).num(13, 23, 9).num(100, 101, 14))]  # tarifa de débito (motivo 14): ignorada
    else:
        L += [d038(11, 32, 50, 50, 200001)]                 # cancelamento de venda no débito, via banco
        L += [d038(12, 22, 100, 0, 100001)]                 # contestação (chargeback) da venda à vista
        L += [d038(13, 52, 100, 0, 100001)]                 # reversão do débito de chargeback
        L += [n035(18, 100, 100002)]                        # cancelamento de venda parcelada, via Net
        L += [n035(18, 20, 100002, tipo="D")]               # desagendamento: ignorado
        L += [d038(14, 18, 25, 25, 0)]                      # débito sem NSU: ignorado
    n = len(L) + 1
    L.append(str(Reg(100).alfa(1, 3, "052").num(4, 7, 1).num(8, 13, n).num(14, 22, PV)))
    grava(nome, L)


if __name__ == "__main__":
    eevc()
    eevc("eevc-rateio.txt", True)
    eevd()
    eefi("eefi-creditos.txt", True)
    eefi("eefi-ajustes.txt", False)
