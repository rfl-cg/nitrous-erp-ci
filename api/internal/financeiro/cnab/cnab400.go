package cnab

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Itaú e Bradesco em CNAB 400 têm registros de 400 posições (header 0, detalhe 1, trailer 9) e quase a mesma
// forma no retorno; as posições de cada campo estão nas tabelas abaixo, no número do manual de cada banco.

// dataGeracao é a data de geração do arquivo de remessa (CNAB 240 e 400): a do pedido ou, sem ela, agora.
func dataGeracao(r Remessa) time.Time {
	if r.Geracao.IsZero() {
		return time.Now()
	}
	return r.Geracao
}

// cabecalho400 abre o header de uma remessa CNAB 400: as posições 1 a 9 (registro «0», operação «1» e «REMESSA») e,
// se servico, as 10 a 26 (serviço «01 COBRANCA»; o Banrisul não grava essas). Devolve também a data de geração, que
// cada banco grava no seu formato (DDMMAA ou AAAAMMDD) e reaproveita no detalhe.
func cabecalho400(r Remessa, servico bool) (h *registro, agora time.Time) {
	agora = dataGeracao(r)
	h = novoRegistro(400)
	h.alfa(1, 1, "0")
	h.alfa(2, 2, "1")
	h.alfa(3, 9, "REMESSA")
	if servico {
		h.alfa(10, 11, "01")
		h.alfa(12, 26, "COBRANCA")
	}
	return h, agora
}

// zerosDetalhe400 zera o desconto (180-192), o IOF (193-205) e o abatimento (206-218) do detalhe: o sistema não
// os envia na remessa de Bradesco, Itaú e Nordeste.
func zerosDetalhe400(d *registro) {
	d.valor(180, 192, decimal.Zero) // desconto
	d.valor(193, 205, decimal.Zero) // IOF
	d.valor(206, 218, decimal.Zero) // abatimento
}

// linhas400 monta o arquivo; cada título pode ocupar mais de um registro (no Itaú, a multa vai num registro à parte).
func linhas400(r Remessa, header *registro, detalhe func(t Titulo) ([]*registro, error)) ([]byte, error) {
	return linhas400T(r, header, detalhe, nil)
}

// linhas400T é linhas400 com um ajuste do trailer (Banrisul grava o valor total dos boletos nele).
func linhas400T(r Remessa, header *registro, detalhe func(t Titulo) ([]*registro, error), trailer func(tr *registro)) ([]byte, error) {
	if len(r.Titulos) == 0 {
		return nil, fmt.Errorf("a remessa não tem boletos")
	}
	var out []string
	header.num(395, 400, 1)
	if header.err != nil {
		return nil, header.err
	}
	out = append(out, header.String())
	for _, t := range r.Titulos {
		rgs, err := detalhe(t)
		if err != nil {
			return nil, err
		}
		for _, rg := range rgs {
			rg.num(395, 400, int64(len(out)+1))
			if rg.err != nil {
				return nil, rg.err
			}
			out = append(out, rg.String())
		}
	}
	tr := novoRegistro(400)
	tr.alfa(1, 1, "9")
	tr.num(395, 400, int64(len(out)+1))
	if trailer != nil {
		trailer(tr)
	}
	if tr.err != nil {
		return nil, tr.err
	}
	out = append(out, tr.String())
	return []byte(strings.Join(out, "\r\n") + "\r\n"), nil
}

// ocorrência de remessa dos dois bancos (CNAB 400): 01 entrada, 02 pedido de baixa, 09 protesto
func ocorrenciaRemessa400(m Movimento) (string, error) {
	switch m {
	case Entrada:
		return "01", nil
	case Baixa:
		return "02", nil
	case Protesto:
		return "09", nil
	}
	return "", fmt.Errorf("movimento %q desconhecido", m)
}

// retorno400 lê o retorno de 400 posições. As posições são as do detalhe de retorno de Itaú e Bradesco.
type retorno400 struct {
	banco  string
	nosso  [2]int // posições do nosso número no detalhe
	motivo [2]int // posições do motivo da rejeição no detalhe
	// identificar lê do header a conta de cobrança (Bradesco: código da empresa; Itaú: agência e conta)
	identificar func(cab linha, ret *Retorno)
	// creditoNaOcorrencia: o banco não traz a data de crédito (296-301) e o crédito é a data da ocorrência (Nordeste)
	creditoNaOcorrencia bool
	// credito lê a data de crédito quando o banco a grava fora de 296-301 em DDMMAA (Sicredi: 329-336 em AAAAMMDD)
	credito     func(l linha) time.Time
	ocorrencias map[string]struct {
		tipo Ocorrencia
		nome string
	}
}

func (p retorno400) ler(b []byte) (Retorno, error) {
	ls := linhasDe(b)
	ret := Retorno{Banco: p.banco, Formato: "cnab400"}
	if len(ls) == 0 {
		return ret, fmt.Errorf("o arquivo está vazio")
	}
	cab := linha(ls[0].texto)
	if len(cab) != 400 || cab.pos(1, 1) != "0" {
		return ret, fmt.Errorf("a primeira linha não é um header CNAB 400 (esperado 400 posições, veio %d)", len(cab))
	}
	if cab.pos(2, 2) != "2" || !strings.HasPrefix(cab.pos(3, 9), "RETORNO") {
		return ret, fmt.Errorf("este arquivo é uma remessa, não um retorno do banco")
	}
	if cab.pos(77, 79) != p.banco {
		return ret, fmt.Errorf("o arquivo é do banco %s, e a forma de pagamento está configurada para o %s", cab.pos(77, 79), p.banco)
	}
	ret.Data = cab.data400(95, 100)
	ret.Empresa = cab.texto(47, 76)
	p.identificar(cab, &ret)
	for _, ln := range ls[1:] {
		l := linha(ln.texto)
		if len(l) != 400 {
			return ret, fmt.Errorf("linha %d tem %d posições; o CNAB 400 usa 400", ln.n, len(l))
		}
		if l.pos(1, 1) != "1" {
			continue
		}
		cod := l.pos(109, 110)
		oc, ok := p.ocorrencias[cod]
		if !ok {
			oc.tipo, oc.nome = OcOutra, "Ocorrência "+cod
		}
		v := leitorValores{l: l, n: ln.n}
		ret.Registros = append(ret.Registros, RegistroRetorno{
			Linha: ln.n, Codigo: cod, Tipo: oc.tipo, Descricao: oc.nome,
			NossoNumero: l.texto(p.nosso[0], p.nosso[1]), SeuNumero: l.texto(117, 126),
			DataOcorrencia: l.data400(111, 116), Vencimento: l.data400(147, 152), ValorTitulo: v.valor(153, 165),
			Tarifa: v.valor(176, 188), Abatimento: v.valor(228, 240), Desconto: v.valor(241, 253),
			ValorPago: v.valor(254, 266), Juros: v.valor(267, 279), DataCredito: l.data400(296, 301), Motivo: l.texto(p.motivo[0], p.motivo[1]),
		})
		if v.err != nil {
			return ret, v.err
		}
		if p.credito != nil {
			ret.Registros[len(ret.Registros)-1].DataCredito = p.credito(l)
		}
		if p.creditoNaOcorrencia {
			ret.Registros[len(ret.Registros)-1].DataCredito = ret.Registros[len(ret.Registros)-1].DataOcorrencia
		}
	}
	return ret, nil
}

func sacado400(t Titulo) (tipo, doc string) {
	switch tipoInscricao(t.Pagador.Documento) {
	case "1":
		return "01", br.Digits(t.Pagador.Documento)
	case "2":
		return "02", br.Digits(t.Pagador.Documento)
	}
	return "00", "0"
}

// especie400: 01 duplicata mercantil, 02 nota promissória e 05 recibo valem nos dois bancos; duplicata de
// serviço é 08 no Itaú e 12 no Bradesco.
func especie400(e string, ds string) string {
	switch strings.ToUpper(e) {
	case "DS":
		return ds
	case "NP":
		return "02"
	case "RC":
		return "05"
	}
	return "01"
}
