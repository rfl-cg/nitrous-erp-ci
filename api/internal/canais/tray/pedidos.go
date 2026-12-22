package tray

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/br"
)

type itemPedidoTray struct {
	Produto    conector.IDFlex `json:"product_id"`
	Variacao   conector.IDFlex `json:"variant_id"`
	Nome       string          `json:"name"`
	Referencia string          `json:"reference"`
	Qtd        inteiro         `json:"quantity"`
	Preco      valor           `json:"price"`
}

type clienteTray struct {
	Nome        string `json:"name"`
	Razao       string `json:"company_name"`
	CPF         string `json:"cpf"`
	CNPJ        string `json:"cnpj"`
	Email       string `json:"email"`
	Telefone    string `json:"phone"`
	Celular     string `json:"cellphone"`
	Endereco    string `json:"address"`
	Numero      string `json:"number"`
	Complemento string `json:"complement"`
	Bairro      string `json:"neighborhood"`
	Cidade      string `json:"city"`
	Estado      string `json:"state"`
	CEP         string `json:"zip_code"`
}

type pedidoTray struct {
	ID         conector.IDFlex `json:"id"`
	Status     string          `json:"status"`
	Data       string          `json:"date"`
	Hora       string          `json:"hour"`
	Modificado string          `json:"modified"`
	Desconto   valor           `json:"discount"`
	Frete      valor           `json:"shipment_value"`
	Total      valor           `json:"total"`
	TotalItens valor           `json:"partial_total"`
	PagoEm     string          `json:"payment_date"`
	Rastreio   string          `json:"sending_code"`
	Cliente    *clienteTray    `json:"Customer"`
	EstadoLoja struct {
		Status string `json:"status"`
	} `json:"OrderStatus"`
	Itens []struct {
		I itemPedidoTray `json:"ProductsSold"`
	} `json:"ProductsSold"`
}

// statusNeutro traduz o status da Tray no status neutro do mapa de status do service. O status é um NOME que o lojista configura na loja
// («Aguardando pagamento», «A ENVIAR», «FINALIZADO»…) e a documentação não traz a lista fechada: o nome é lido pelas palavras e, quando
// nenhuma serve, vale a data de pagamento (paga = «pago», sem data = «aguardando pagamento»). O lojista ajusta a situação da venda de cada
// status neutro na aba Configurações dos canais.
//
// Negação (ROB-108): a palavra depois de «não», «sem» ou «nunca» não conta («Pagamento não aprovado» não é pago; «Não entregue» não é
// entregue). Negar pagamento («não aprovado», «não confirmado», «sem pagamento») deixa o pedido aguardando pagamento, que não lança
// estoque nem financeiro, mesmo quando o resto do nome diz «pago» ou «pronto para envio» (os dois lançam); «enviado» e «entregue» ficam,
// porque a mercadoria já saiu; negar qualquer outra coisa («não entregue», «não enviado») não diz em que etapa o pedido está, então vale a
// data de pagamento, como num nome desconhecido.
func statusNeutro(nome string, pagoEm time.Time) string {
	n := strings.ToLower(br.SemAcento(strings.TrimSpace(nome)))
	n, pagamentoNegado := tirarNegados(n)
	st, ok := statusPorPalavras(n)
	if pagamentoNegado && (!ok || st == "pago" || st == "pronto_envio") {
		return "aguardando_pagamento"
	}
	if ok {
		return st
	}
	if !pagoEm.IsZero() {
		return "pago"
	}
	return "aguardando_pagamento"
}

// negadores abrem a negação; folgas são as palavras de ligação que podem vir entre o negador e a palavra negada («não foi aprovado»).
var (
	negadores = map[string]bool{"nao": true, "sem": true, "nunca": true, "nenhum": true, "nenhuma": true}
	folgas    = map[string]bool{"foi": true, "esta": true, "ainda": true, "ja": true, "e": true, "o": true, "a": true, "de": true, "do": true, "da": true, "um": true, "uma": true}
)

// tirarNegados tira do nome (já sem acento e em minúsculas) os negadores e a palavra que cada um nega, e diz se a palavra negada era de
// pagamento. Sem negador devolve o nome intacto: os status sem negação seguem lidos exatamente como antes.
func tirarNegados(n string) (string, bool) {
	palavras := strings.FieldsFunc(n, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	temNegador := false
	for _, w := range palavras {
		if negadores[w] {
			temNegador = true
			break
		}
	}
	if !temNegador {
		return n, false
	}
	var fica []string
	negando, pagamentoNegado := false, false
	for _, w := range palavras {
		switch {
		case negadores[w]:
			negando = true
		case negando && folgas[w]:
		case negando:
			negando = false
			if strings.HasPrefix(w, "pag") || strings.HasPrefix(w, "aprovad") || strings.HasPrefix(w, "confirmad") {
				pagamentoNegado = true
			}
		default:
			fica = append(fica, w)
		}
	}
	return strings.Join(fica, " "), pagamentoNegado
}

// statusPorPalavras lê o nome (sem acento, minúsculas) pelas palavras; ok é falso quando nenhuma serve.
func statusPorPalavras(n string) (string, bool) {
	tem := func(ps ...string) bool {
		for _, p := range ps {
			if strings.Contains(n, p) {
				return true
			}
		}
		return false
	}
	switch {
	case tem("cancel"):
		return "cancelado", true
	case tem("devol", "estorn", "reembols", "chargeback"):
		return "devolucao", true
	case tem("recusad", "negad", "expirad", "fraude", "reprovad"):
		return "invalido", true
	case tem("entregue", "finaliz", "conclu"):
		return "entregue", true
	case tem("enviado", "transporte", "despachad", "postad", "a caminho"):
		return "enviado", true
	case tem("a enviar", "separa", "pronto", "preparand", "embalad", "aguardando envio", "aguardando retirada"):
		return "pronto_envio", true
	case tem("aguardando", "pendente", "aberto", "analise"):
		return "aguardando_pagamento", true
	case tem("parcial"):
		return "pago_parcial", true
	case tem("pago", "aprovad", "confirmad"):
		return "pago", true
	}
	return "", false
}

func (p pedidoTray) nomeDoStatus() string {
	if s := strings.TrimSpace(p.Status); s != "" {
		return s
	}
	return p.EstadoLoja.Status
}

func (p pedidoTray) criadoEm() time.Time {
	data := strings.TrimSpace(p.Data)
	if h := strings.TrimSpace(p.Hora); h != "" && len(data) == 10 {
		data += " " + h
	}
	return tempoTray(data)
}

func (p pedidoTray) paraNeutro(detalhado bool) conector.PedidoCanal {
	pagoEm := tempoTray(p.PagoEm)
	status := statusNeutro(p.nomeDoStatus(), pagoEm)
	out := conector.PedidoCanal{ExtID: string(p.ID), ExtEnvioID: strings.TrimSpace(p.Rastreio), Status: status, CriadoEm: p.criadoEm(), Detalhado: detalhado}
	if status == "cancelado" {
		out.MotivoCancel = "Cancelado na loja"
	}
	if status != "aguardando_pagamento" && status != "cancelado" && status != "invalido" {
		out.PagoEm = pagoEm
	}
	// O desconto do pedido (cupom, promoção) é rateado entre os itens: o total das mercadorias é o que o cliente pagou sem o frete.
	var bruto decimal.Decimal
	for _, i := range p.Itens {
		bruto = bruto.Add(i.I.Preco.d.Mul(decimal.NewFromInt(int64(i.I.Qtd))))
	}
	fator := decimal.NewFromInt(1)
	if d := p.Desconto.d; d.IsPositive() && bruto.IsPositive() {
		fator = decimal.Zero // desconto de 100% (ou maior): as mercadorias saem a zero, nunca com preço negativo
		if d.LessThan(bruto) {
			fator = bruto.Sub(d).Div(bruto)
		}
	}
	var soma decimal.Decimal
	for _, x := range p.Itens {
		i := x.I
		preco := i.Preco.d.Mul(fator).Round(2)
		it := conector.ItemPedido{AnuncioExtID: string(i.Produto), SKU: strings.TrimSpace(i.Referencia), Titulo: i.Nome, Qtd: int(i.Qtd), Preco: preco}
		if v := string(i.Variacao); !br.SoZeros(v) { // produto simples: variant_id vem 0 ou vazio
			it.VariacaoExtID = v
		}
		out.Itens = append(out.Itens, it)
		soma = soma.Add(preco.Mul(decimal.NewFromInt(int64(i.Qtd))))
	}
	out.Total = soma.Round(2)
	if len(p.Itens) == 0 {
		out.Total = p.TotalItens.d.Round(2)
	}
	out.Frete = decimal.Max(p.Frete.d.Round(2), decimal.Zero)
	if cl := p.Cliente; detalhado && cl != nil {
		doc := conector.DocumentoDoComprador(cl.CNPJ)
		if len(doc) != 14 {
			doc = conector.DocumentoDoComprador(cl.CPF)
		}
		nome := strings.TrimSpace(cl.Nome)
		if len(doc) == 14 && strings.TrimSpace(cl.Razao) != "" {
			nome = strings.TrimSpace(cl.Razao)
		}
		tel := strings.TrimSpace(cl.Celular)
		if tel == "" {
			tel = strings.TrimSpace(cl.Telefone)
		}
		out.Comprador = nome
		out.Cliente = conector.CompradorCanal{Nome: nome, Documento: doc, Email: strings.TrimSpace(cl.Email), Telefone: tel,
			Endereco: conector.EnderecoCanal{CEP: br.Digits(cl.CEP), Logradouro: strings.TrimSpace(cl.Endereco), Numero: strings.TrimSpace(cl.Numero),
				Complemento: strings.TrimSpace(cl.Complemento), Bairro: strings.TrimSpace(cl.Bairro), Cidade: strings.TrimSpace(cl.Cidade), UF: conector.UFDe(cl.Estado, cl.Estado)}}
		switch len(doc) {
		case 11:
			out.Cliente.Tipo = "PF"
		case 14:
			out.Cliente.Tipo = "PJ"
		}
		if out.Cliente.Endereco.Numero == "" {
			out.Cliente.Endereco.Numero = "S/N"
		}
	}
	return out
}

const porPaginaPedidos = 50 // máximo da Tray

// ListarPedidos devolve os pedidos da loja alterados desde «desde». A lista da Tray só traz o resumo (os itens não vêm), então cada pedido é
// lido por inteiro (/orders/{id}/complete): uma chamada a mais por pedido, dentro da cota de 180 por minuto. A lista vai do mais
// recentemente alterado para o mais antigo e a leitura para no primeiro pedido anterior a «desde» (o filtro por data da Tray não foi
// confirmado na documentação). O cursor é o número da página.
func (c *Conector) ListarPedidos(ctx context.Context, cr conector.Credencial, desde time.Time, cursor string) (conector.Pagina[conector.PedidoCanal], error) {
	pag, err := conector.PaginaDoCursor(cursor)
	if err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	if desde.IsZero() {
		desde = c.agora().AddDate(0, 0, -30)
	}
	r, err := c.enviar(ctx, cr, http.MethodGet, "/orders", url.Values{"limit": {strconv.Itoa(porPaginaPedidos)}, "page": {strconv.Itoa(pag)}, "sort": {"modified_desc"}}, nil)
	if err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	if r.status == http.StatusNotFound { // a Tray responde 404 quando a lista é vazia
		return conector.Pagina[conector.PedidoCanal]{}, nil
	}
	if err := traduzir(r); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	var env struct {
		Paging  pagina `json:"paging"`
		Pedidos []struct {
			P pedidoTray `json:"Order"`
		} `json:"Orders"`
	}
	if err := lerCorpo(r.corpo, &env); err != nil {
		return conector.Pagina[conector.PedidoCanal]{}, err
	}
	out := conector.Pagina[conector.PedidoCanal]{}
	fim := false
	for _, x := range env.Pedidos {
		alterado := tempoTray(x.P.Modificado)
		if alterado.IsZero() {
			alterado = x.P.criadoEm()
		}
		if !alterado.IsZero() && alterado.Before(desde) {
			fim = true // do mais novo para o mais antigo: o resto é anterior
			break
		}
		if !conector.IDSeguro(string(x.P.ID)) {
			continue
		}
		p, err := c.ObterPedido(ctx, cr, string(x.P.ID))
		if err != nil {
			if reg, ok := conector.Regra(err); ok && reg.Codigo == "nao_encontrado" {
				continue // o pedido sumiu entre a lista e a leitura
			}
			return conector.Pagina[conector.PedidoCanal]{}, err
		}
		out.Itens = append(out.Itens, p)
	}
	if !fim && env.Paging.temProxima(len(env.Pedidos), porPaginaPedidos) && len(env.Pedidos) > 0 {
		out.Proximo = strconv.Itoa(pag + 1)
	}
	return out, nil
}

// ObterPedido busca um pedido por inteiro: itens, comprador, documento e endereço.
func (c *Conector) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	id = strings.TrimSpace(id)
	if !conector.IDSeguro(id) {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "Pedido sem identificação na Tray."}
	}
	var env struct {
		Pedido  *pedidoTray  `json:"Order"`
		Cliente *clienteTray `json:"Customer"`
	}
	if err := c.chamar(ctx, cr, http.MethodGet, "/orders/"+id+"/complete", nil, nil, &env); err != nil {
		return conector.PedidoCanal{}, err
	}
	if env.Pedido == nil || env.Pedido.ID == "" {
		return conector.PedidoCanal{}, &conector.ErrRegra{Codigo: "nao_encontrado", Msg: "A Tray não encontrou o pedido."}
	}
	if env.Pedido.Cliente == nil {
		env.Pedido.Cliente = env.Cliente // a documentação mostra o comprador dentro do pedido; aceita também no topo da resposta
	}
	return env.Pedido.paraNeutro(true), nil
}
