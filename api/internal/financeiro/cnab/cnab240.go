package cnab

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Motor do CNAB 240 de cobrança no padrão FEBRABAN: header de arquivo (0), header de lote (1), segmentos P, Q e R
// (3), trailer de lote (5) e trailer de arquivo (9). Os bancos mudam só o que está em perfil240.

type perfil240 struct {
	banco, nomeBanco string
	versaoArquivo    string
	versaoLote       string
	// convenio devolve as 20 posições do campo "convênio" dos headers
	convenio func(c Cedente) string
	// nossoP devolve as 20 posições do nosso número no segmento P
	nossoP func(n Nosso) string
	// carteiraP: código da carteira (1 posição) do segmento P
	carteiraP string
	// convenioRetorno tira o código do convênio das 20 posições do header do retorno
	convenioRetorno func(campo string) string

	// Ajustes opcionais dos bancos que fogem do padrão FEBRABAN. Sem eles, vale o desenho do BB.
	densidade    string                                   // posições 167-171 do header de arquivo ("01600" quando vazio)
	arquivo      func(h *registro, r Remessa)             // conta do cedente no header de arquivo (posições 9 a 72)
	lote         func(l *registro, r Remessa)             // conta do cedente no header de lote (posições 9 a 73)
	titulo       func(pp *registro, r Remessa, t Titulo)  // conta, nosso número e características do segmento P (posições 18 a 62)
	ajusteP      func(pp *registro, r Remessa, t Titulo)  // acertos finais do segmento P, depois de todos os campos padrão
	semMensagens bool                                     // não grava as instruções livres do segmento R
	pos          posicoesT                                // posições do segmento T no retorno (zero = padrão)
	identificar  func(cab, primeiroT linha, ret *Retorno) // conta de cobrança do arquivo de retorno
	ocorrencias  map[string]defOcorrencia                 // códigos de movimento do retorno (nil = ocorrencias240)
}

// defOcorrencia é o que um código de movimento do retorno significa para o ERP.
type defOcorrencia = struct {
	tipo Ocorrencia
	nome string
}

// posicoesT são as posições do segmento T do retorno que mudam de banco para banco; zero vale o padrão FEBRABAN.
type posicoesT struct {
	nosso, seu, seuAlt, venc, valor, tarifa, motivo [2]int
}

func (p posicoesT) comPadrao() posicoesT {
	pad := func(v *[2]int, a, b int) {
		if v[0] == 0 {
			*v = [2]int{a, b}
		}
	}
	pad(&p.nosso, 38, 57)
	pad(&p.seu, 106, 130)
	pad(&p.seuAlt, 59, 73)
	pad(&p.venc, 74, 81)
	pad(&p.valor, 82, 96)
	pad(&p.tarifa, 199, 213)
	pad(&p.motivo, 214, 223)
	return p
}

// arquivoPadrao: tipo e CNPJ, convênio, agência e conta nas posições do BB.
func (p perfil240) arquivoPadrao(h *registro, r Remessa) {
	h.alfa(18, 18, tipoInscricao(r.Documento))
	h.digitos(19, 32, r.Documento)
	h.alfa(33, 52, p.convenio(r.Cedente))
	h.digitos(53, 57, r.Agencia)
	h.alfa(58, 58, r.AgenciaDV)
	h.digitos(59, 70, r.Conta)
	h.alfa(71, 71, r.ContaDV)
}

func (p perfil240) lotePadrao(l *registro, r Remessa) {
	l.alfa(18, 18, tipoInscricao(r.Documento))
	l.digitos(19, 33, r.Documento)
	l.alfa(34, 53, p.convenio(r.Cedente))
	l.digitos(54, 58, r.Agencia)
	l.alfa(59, 59, r.AgenciaDV)
	l.digitos(60, 71, r.Conta)
	l.alfa(72, 72, r.ContaDV)
}

func (p perfil240) tituloPadrao(pp *registro, r Remessa, t Titulo) {
	pp.digitos(18, 22, r.Agencia)
	pp.alfa(23, 23, r.AgenciaDV)
	pp.digitos(24, 35, r.Conta)
	pp.alfa(36, 36, r.ContaDV)
	pp.alfa(38, 57, p.nossoP(t.Nosso))
	pp.alfa(58, 58, p.carteiraP)
	pp.alfa(59, 59, "1") // cobrança registrada
	pp.alfa(60, 60, "1") // título tradicional
	pp.alfa(61, 61, "2") // o cliente emite (o Nitrous imprime)
	pp.alfa(62, 62, "2") // o cliente distribui
}

func (p perfil240) gerar(r Remessa) ([]byte, error) {
	if len(r.Titulos) == 0 {
		return nil, fmt.Errorf("a remessa não tem boletos")
	}
	var linhas []string
	add := func(rg *registro) error {
		if rg.err != nil {
			return rg.err
		}
		linhas = append(linhas, rg.String())
		return nil
	}
	agora := dataGeracao(r)

	// header de arquivo
	h := novoRegistro(240)
	h.alfa(1, 3, p.banco)
	h.alfa(4, 7, "0000")
	h.alfa(8, 8, "0")
	h.alfa(73, 102, r.Nome)
	h.alfa(103, 132, p.nomeBanco)
	h.alfa(143, 143, "1")
	h.data240(144, 151, agora)
	h.alfa(152, 157, agora.Format("150405"))
	h.num(158, 163, int64(r.Numero))
	h.alfa(164, 166, p.versaoArquivo)
	dens := p.densidade
	if dens == "" {
		dens = "01600"
	}
	h.alfa(167, 171, dens)
	if p.arquivo != nil {
		p.arquivo(h, r)
	} else {
		p.arquivoPadrao(h, r)
	}
	if err := add(h); err != nil {
		return nil, err
	}

	// header de lote
	l := novoRegistro(240)
	l.alfa(1, 3, p.banco)
	l.alfa(4, 7, "0001")
	l.alfa(8, 8, "1")
	l.alfa(9, 9, "R")
	l.alfa(10, 11, "01")
	l.alfa(14, 16, p.versaoLote)
	l.alfa(74, 103, r.Nome)
	l.num(184, 191, int64(r.Numero))
	l.data240(192, 199, agora)
	if p.lote != nil {
		p.lote(l, r)
	} else {
		p.lotePadrao(l, r)
	}
	if err := add(l); err != nil {
		return nil, err
	}

	seq := 0
	var total decimal.Decimal
	for _, t := range r.Titulos {
		mov := map[Movimento]string{Entrada: "01", Baixa: "02", Protesto: "09"}[t.Movimento]
		if mov == "" {
			return nil, fmt.Errorf("movimento %q desconhecido", t.Movimento)
		}
		seq++
		pp := novoRegistro(240)
		cabSegmento(pp, p.banco, seq, "P", mov)
		if p.titulo != nil {
			p.titulo(pp, r, t)
		} else {
			p.tituloPadrao(pp, r, t)
		}
		pp.alfa(63, 77, t.SeuNumero)
		pp.data240(78, 85, t.Vencimento)
		pp.valor(86, 100, t.Valor)
		pp.alfa(107, 108, especie240(t.Especie))
		pp.alfa(109, 109, map[bool]string{true: "A", false: "N"}[t.Aceite])
		pp.data240(110, 117, t.Emissao)
		if t.MoraPct.IsPositive() {
			pp.alfa(118, 118, "2") // taxa mensal
			pp.data240(119, 126, t.Vencimento.AddDate(0, 0, 1))
			pp.valor(127, 141, t.MoraPct)
		} else {
			pp.alfa(118, 118, "3") // isento
			pp.data240(119, 126, time.Time{})
			pp.valor(127, 141, decimal.Zero)
		}
		pp.alfa(142, 142, "0") // sem desconto
		pp.data240(143, 150, time.Time{})
		pp.valor(151, 165, decimal.Zero)
		pp.valor(166, 180, decimal.Zero)
		pp.valor(181, 195, decimal.Zero)
		pp.alfa(196, 220, t.SeuNumero)
		if t.DiasProtesto > 0 {
			pp.alfa(221, 221, "1") // protestar em dias corridos
			pp.num(222, 223, int64(t.DiasProtesto))
		} else {
			pp.alfa(221, 221, "3") // não protestar
			pp.num(222, 223, 0)
		}
		pp.alfa(224, 224, "0")
		pp.num(225, 227, 0)
		pp.alfa(228, 229, "09") // real
		pp.num(230, 239, 0)
		if p.ajusteP != nil {
			p.ajusteP(pp, r, t)
		}
		if err := add(pp); err != nil {
			return nil, err
		}

		seq++
		q := novoRegistro(240)
		cabSegmento(q, p.banco, seq, "Q", mov)
		q.alfa(18, 18, tipoInscricao(t.Pagador.Documento))
		q.digitos(19, 33, t.Pagador.Documento)
		q.alfa(34, 73, t.Pagador.Nome)
		q.alfa(74, 113, t.Pagador.Endereco)
		q.alfa(114, 128, t.Pagador.Bairro)
		cep := br.Digits(t.Pagador.CEP)
		if len(cep) == 8 {
			q.alfa(129, 133, cep[:5])
			q.alfa(134, 136, cep[5:])
		} else {
			q.alfa(129, 133, "00000")
			q.alfa(134, 136, "000")
		}
		q.alfa(137, 151, t.Pagador.Cidade)
		q.alfa(152, 153, t.Pagador.UF)
		q.alfa(154, 154, "0")
		q.digitos(155, 169, "")
		q.digitos(210, 212, "")
		if err := add(q); err != nil {
			return nil, err
		}

		if t.Movimento == Entrada {
			seq++
			rr := novoRegistro(240)
			cabSegmento(rr, p.banco, seq, "R", mov)
			rr.alfa(18, 18, "0")
			rr.data240(19, 26, time.Time{})
			rr.valor(27, 41, decimal.Zero)
			rr.alfa(42, 42, "0")
			rr.data240(43, 50, time.Time{})
			rr.valor(51, 65, decimal.Zero)
			if t.MultaPct.IsPositive() {
				rr.alfa(66, 66, "2") // percentual
				rr.data240(67, 74, t.Vencimento.AddDate(0, 0, 1))
				rr.valor(75, 89, t.MultaPct)
			} else {
				rr.alfa(66, 66, "0")
				rr.data240(67, 74, time.Time{})
				rr.valor(75, 89, decimal.Zero)
			}
			if !p.semMensagens {
				rr.alfa(100, 139, t.Instrucao1)
				rr.alfa(140, 179, t.Instrucao2)
			}
			rr.num(200, 207, 0)
			if err := add(rr); err != nil {
				return nil, err
			}
		}
		total = total.Add(t.Valor)
	}

	// trailer de lote
	tl := novoRegistro(240)
	tl.alfa(1, 3, p.banco)
	tl.alfa(4, 7, "0001")
	tl.alfa(8, 8, "5")
	tl.num(18, 23, int64(len(linhas)-1+1)) // header do lote + segmentos + este trailer (sem o header do arquivo)
	tl.num(24, 29, int64(len(r.Titulos)))
	tl.valor(30, 46, total)
	tl.num(47, 52, 0)
	tl.valor(53, 69, decimal.Zero)
	tl.num(70, 75, 0)
	tl.valor(76, 92, decimal.Zero)
	if err := add(tl); err != nil {
		return nil, err
	}

	// trailer de arquivo
	ta := novoRegistro(240)
	ta.alfa(1, 3, p.banco)
	ta.alfa(4, 7, "9999")
	ta.alfa(8, 8, "9")
	ta.num(18, 23, 1)
	ta.num(24, 29, int64(len(linhas)+1))
	ta.num(30, 35, 0)
	if err := add(ta); err != nil {
		return nil, err
	}
	return []byte(strings.Join(linhas, "\r\n") + "\r\n"), nil
}

func cabSegmento(r *registro, banco string, seq int, seg, mov string) {
	r.alfa(1, 3, banco)
	r.alfa(4, 7, "0001")
	r.alfa(8, 8, "3")
	r.num(9, 13, int64(seq))
	r.alfa(14, 14, seg)
	r.alfa(16, 17, mov)
}

// especie240 traduz a sigla da configuração para o código FEBRABAN (02 duplicata mercantil, 04 duplicata de
// serviço, 12 nota promissória e 17 recibo).
func especie240(e string) string {
	switch strings.ToUpper(e) {
	case "DS":
		return "04"
	case "NP":
		return "12"
	case "RC":
		return "17"
	}
	return "02"
}

// ocorrências do CNAB 240 (FEBRABAN) que mudam algo no ERP
var ocorrencias240 = map[string]struct {
	tipo Ocorrencia
	nome string
}{
	"02": {OcConfirmada, "Entrada confirmada"},
	"03": {OcRejeitada, "Entrada rejeitada"},
	"06": {OcLiquidada, "Liquidação"},
	"09": {OcBaixada, "Baixa"},
	"10": {OcBaixada, "Baixa por solicitação"},
	"15": {OcLiquidada, "Liquidação em cartório"},
	"17": {OcLiquidada, "Liquidação após baixa"},
	"19": {OcProtestada, "Confirmação do pedido de protesto"},
	"23": {OcProtestada, "Remetido a cartório"},
}

// ocorrenciasRegistrada é o conjunto de códigos de movimento dos bancos com «registro» (Sicoob, Sicredi e Santander); só leitura.
var ocorrenciasRegistrada = map[string]defOcorrencia{
	"02": {OcConfirmada, "Entrada confirmada"},
	"03": {OcRejeitada, "Entrada rejeitada"},
	"06": {OcLiquidada, "Liquidação"},
	"09": {OcBaixada, "Baixa"},
	"17": {OcLiquidada, "Liquidação após baixa ou título não registrado"},
	"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
	"23": {OcProtestada, "Remessa a cartório"},
	"25": {OcProtestada, "Protestado e baixado"},
}

func (p perfil240) ler(b []byte) (Retorno, error) {
	ls := linhasDe(b)
	if len(ls) == 0 {
		return Retorno{}, fmt.Errorf("o arquivo está vazio")
	}
	ret := Retorno{Banco: p.banco, Formato: "cnab240"}
	cab := linha(ls[0].texto)
	if len(cab) != 240 || cab.pos(8, 8) != "0" {
		return ret, fmt.Errorf("a primeira linha não é um header CNAB 240 (esperado 240 posições, veio %d)", len(cab))
	}
	if cab.pos(1, 3) != p.banco {
		return ret, fmt.Errorf("o arquivo é do banco %s, e a forma de pagamento está configurada para o %s", cab.pos(1, 3), p.banco)
	}
	if cab.pos(143, 143) != "2" {
		return ret, fmt.Errorf("este arquivo é uma remessa, não um retorno do banco")
	}
	ret.Empresa = cab.texto(73, 102)
	ret.Data = cab.data240(144, 151)
	fmt.Sscan(cab.pos(158, 163), &ret.Numero)
	var primeiroT linha
	for _, ln := range ls[1:] {
		if l := linha(ln.texto); len(l) == 240 && l.pos(8, 8) == "3" && l.pos(14, 14) == "T" {
			primeiroT = l
			break
		}
	}
	if p.identificar != nil {
		p.identificar(cab, primeiroT, &ret)
	} else {
		ret.Agencia, ret.Conta, ret.Convenio = cab.texto(53, 57), cab.texto(59, 70), p.convenioRetorno(cab.pos(33, 52))
		ret.Identifica = []string{"agencia", "conta", "convenio"}
	}
	ps := p.pos.comPadrao()
	mapa := p.ocorrencias
	if mapa == nil {
		mapa = ocorrencias240
	}

	// o segmento T só fecha com o U: é no U que estão o valor pago e a data do pagamento
	var atual *RegistroRetorno
	temU := false
	fecha := func() error {
		if atual == nil {
			return nil
		}
		if !temU {
			return fmt.Errorf("linha %d: segmento T sem o segmento U", atual.Linha)
		}
		ret.Registros = append(ret.Registros, *atual)
		atual, temU = nil, false
		return nil
	}
	for _, ln := range ls[1:] {
		l := linha(ln.texto)
		if len(l) != 240 {
			return ret, fmt.Errorf("linha %d tem %d posições; o CNAB 240 usa 240", ln.n, len(l))
		}
		if l.pos(8, 8) != "3" {
			continue
		}
		v := leitorValores{l: l, n: ln.n}
		switch l.pos(14, 14) {
		case "T":
			if err := fecha(); err != nil {
				return ret, err
			}
			cod := l.pos(16, 17)
			oc, ok := mapa[cod]
			if !ok {
				oc.tipo, oc.nome = OcOutra, "Ocorrência "+cod
			}
			atual = &RegistroRetorno{Linha: ln.n, Codigo: cod, Tipo: oc.tipo, Descricao: oc.nome,
				NossoNumero: l.texto(ps.nosso[0], ps.nosso[1]), SeuNumero: l.texto(ps.seu[0], ps.seu[1]), Vencimento: l.data240(ps.venc[0], ps.venc[1]),
				ValorTitulo: v.valor(ps.valor[0], ps.valor[1]), Tarifa: v.valor(ps.tarifa[0], ps.tarifa[1]), Motivo: l.texto(ps.motivo[0], ps.motivo[1])}
			if atual.SeuNumero == "" {
				atual.SeuNumero = l.texto(ps.seuAlt[0], ps.seuAlt[1])
			}
		case "U":
			if atual != nil {
				atual.Juros = v.valor(18, 32)
				atual.Desconto = v.valor(33, 47)
				atual.Abatimento = v.valor(48, 62)
				atual.ValorPago = v.valor(78, 92)
				atual.DataOcorrencia = l.data240(138, 145)
				atual.DataCredito = l.data240(146, 153)
				temU = true
			}
		}
		if v.err != nil {
			return ret, v.err
		}
	}
	return ret, fecha()
}

type linhaN struct {
	n     int
	texto string
}

// linhasDe separa o arquivo em linhas, tolerando CRLF, LF e a linha final em branco, e numera a partir de 1.
func linhasDe(b []byte) []linhaN {
	var out []linhaN
	for i, s := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		s = strings.TrimRight(s, "\r")
		if strings.TrimSpace(s) == "" {
			continue
		}
		out = append(out, linhaN{i + 1, s})
	}
	return out
}
