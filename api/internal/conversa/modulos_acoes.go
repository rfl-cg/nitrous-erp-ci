package conversa

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// ---------- financeiro ----------

type padroesFin struct {
	forma, conta, plano uuid.UUID
	planoDoHistorico    bool
}

// padroesFinanceiro escolhe a forma de pagamento, a conta bancária da loja e o plano de contas que a pessoa não disse: os da última conta
// da mesma pessoa, ou os primeiros da lista. O cartão mostra os três para a pessoa conferir antes de confirmar.
func (s *Service) padroesFinanceiro(ctx context.Context, tipo string, pessoa *uuid.UUID, loja uuid.UUID) (padroesFin, error) {
	var p padroesFin
	mov := map[string]string{"pagar": "pagamento", "receber": "recebimento"}[tipo]
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var contaForma *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT f.id, f.conta_bancaria_id FROM formas_pagamento f WHERE f.ativo AND f.confirmacao_automatica = 'nunca' AND f.disponivel_em IN ('pagar_receber', $1) ORDER BY f.ordem, f.nome LIMIT 1`, tipo).Scan(&p.forma, &contaForma)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if contaForma != nil {
			err := tx.QueryRow(ctx, `SELECT c.id FROM contas_bancarias c WHERE c.id = $1 AND c.ativo AND EXISTS (SELECT 1 FROM conta_bancaria_lojas x WHERE x.conta_id = c.id AND x.loja_id = $2)`, *contaForma, loja).Scan(&p.conta)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
		}
		if p.conta == uuid.Nil {
			err := tx.QueryRow(ctx, `SELECT c.id FROM contas_bancarias c WHERE c.ativo AND EXISTS (SELECT 1 FROM conta_bancaria_lojas x WHERE x.conta_id = c.id AND x.loja_id = $1) ORDER BY c.nome LIMIT 1`, loja).Scan(&p.conta)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
		}
		if pessoa != nil {
			err := tx.QueryRow(ctx, `SELECT l.plano_conta_id FROM lancamentos l JOIN plano_contas pc ON pc.id = l.plano_conta_id AND pc.ativo WHERE l.tipo = $1 AND l.pessoa_id = $2 AND l.deleted_at IS NULL ORDER BY l.created_at DESC LIMIT 1`, tipo, *pessoa).Scan(&p.plano)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
			p.planoDoHistorico = p.plano != uuid.Nil
		}
		if p.plano == uuid.Nil {
			err := tx.QueryRow(ctx, `SELECT id FROM plano_contas WHERE ativo AND nivel = 3 AND movimentacao = $1 ORDER BY codigo LIMIT 1`, mov).Scan(&p.plano)
			if err != nil && err != pgx.ErrNoRows {
				return err
			}
		}
		return nil
	})
	return p, err
}

func (m *mod) lancarConta(ctx context.Context, c *CmdModulo) error {
	tipo := c.Tipo
	v, ok := qtdPositiva(c.Valor)
	if !ok {
		m.r.dizer("Qual o valor? Exemplo: «conta a " + tipo + " de 350 para Distribuidora Norte vence sexta».")
		return nil
	}
	papel := cadastros.Fornecedor
	if tipo == "receber" {
		papel = cadastros.Cliente
	}
	var pessoa *achado
	if c.Pessoa != "" || c.Fixos["pessoa"] != "" {
		p, ok, err := m.pessoa(ctx, c, papel, "pessoa", c.Pessoa)
		if err != nil || !ok {
			return err
		}
		pessoa = p
	}
	var pid *uuid.UUID
	if pessoa != nil {
		pid = &pessoa.id
	}
	pad, err := m.s.padroesFinanceiro(ctx, tipo, pid, m.pr.LojaID)
	if err != nil {
		return err
	}
	if pad.forma == uuid.Nil || pad.conta == uuid.Nil || pad.plano == uuid.Nil {
		m.r.dizer("Faltam cadastros para lançar nesta conversa (forma de pagamento, conta bancária da loja ou plano de contas). Lance pela tela de Financeiro.")
		return nil
	}
	venc := c.Inicio
	var extras []string
	if venc == "" {
		venc = br.Hoje()
		extras = append(extras, "Vencimento não informado: considerado hoje. Confira antes de confirmar.")
	}
	desc := c.Descricao
	if desc == "" {
		desc = map[string]string{"pagar": "Conta a pagar", "receber": "Conta a receber"}[tipo]
		if pessoa != nil {
			desc += " - " + pessoa.nome
		}
	}
	campos := map[string]any{
		"descricao": desc, "vencimento": venc, "valor": v.StringFixed(2),
		"forma_pagamento_id": pad.forma.String(), "conta_bancaria_id": pad.conta.String(), "plano_conta_id": pad.plano.String(),
		"pago": false, // a conversa nunca baixa ao lançar: a conta nasce em aberto (baixar é outro comando, com a sua confirmação)
	}
	if pessoa != nil {
		campos["pessoa_id"] = pessoa.id.String()
	}
	if !pad.planoDoHistorico {
		extras = append(extras, "Plano de contas escolhido pelo sistema (o primeiro da lista): confira a categoria.")
	}
	return m.propor(ctx, "criar_lancamento", map[string]any{"tipo": tipo, "campos": campos}, extras...)
}

func (m *mod) baixarConta(ctx context.Context, c *CmdModulo) error {
	var alvo *financeiro.LancamentoResumo
	if id := c.Fixos["lancamento"]; id != "" {
		u, err := uuid.Parse(id)
		if err != nil {
			return apperr.Invalid(map[string]string{"lancamento": "Id inválido."})
		}
		for _, tipo := range []string{"pagar", "receber"} {
			if c.Tipo != "" && c.Tipo != tipo {
				continue
			}
			l, err := m.s.fin.Obter(ctx, tipo, u)
			if err != nil {
				if ap, ok := apperr.As(err); ok && ap.Kind == apperr.KindNotFound {
					continue
				}
				return err
			}
			alvo = &l.LancamentoResumo
			break
		}
		if alvo == nil {
			return apperr.NotFound("Conta")
		}
	} else {
		if strings.TrimSpace(c.Termo) == "" && c.Numero == 0 {
			m.r.dizer("Qual conta? Diga parte da descrição ou o nome de quem paga ou recebe, ex.: «baixa a conta da energia».")
			return nil
		}
		tipos := []string{c.Tipo}
		if c.Tipo == "" {
			tipos = []string{"pagar", "receber"}
		}
		var achadas []financeiro.LancamentoResumo
		for _, tipo := range tipos {
			pg, err := m.s.fin.Listar(ctx, tipo, financeiro.FiltroLancamentos{Q: c.Termo, Numero: c.Numero, Page: 1, PerPage: 25})
			if err != nil {
				if ap, ok := apperr.As(err); ok && ap.Kind == apperr.KindForbidden && len(tipos) > 1 {
					continue // sem permissão de ver um dos tipos: procura só no outro
				}
				return err
			}
			for _, l := range pg.Items {
				if (l.Status == "em_aberto" || l.Status == "atrasado" || l.Status == "parcial") && num.DecOuZero(l.Saldo).IsPositive() {
					achadas = append(achadas, l)
				}
			}
		}
		switch {
		case len(achadas) == 0:
			m.r.dizer("Nenhuma conta em aberto encontrada para «" + strings.TrimSpace(c.Termo+" "+numeroTexto(c.Numero)) + "».")
			return nil
		case len(achadas) > 1:
			if len(achadas) > 6 {
				achadas = achadas[:6]
			}
			ops := make([]opc, len(achadas))
			for i, l := range achadas {
				ops[i] = opc{l.ID.String(), "nº " + numeroTexto(l.Numero) + " · " + l.Descricao, l.EntidadeNome + " · vence " + br.DataBR(l.Vencimento) + " · saldo " + brl(l.Saldo) + " (a " + l.Tipo + ")"}
			}
			cp := *c
			cp.Tipo = "" // o tipo sai do que o chip escolher
			m.escolha(&cp, "lancamento", "Há mais de uma conta em aberto. Qual delas?", ops)
			return nil
		}
		alvo = &achadas[0]
	}
	if !(num.DecOuZero(alvo.Saldo).IsPositive()) || alvo.Status == "cancelado" {
		m.r.dizer("A conta nº " + numeroTexto(alvo.Numero) + " não tem saldo em aberto.")
		return nil
	}
	extras := []string{"Baixa do saldo integral: " + brl(alvo.Saldo) + " (vencimento " + br.DataBR(alvo.Vencimento) + ", " + alvo.EntidadeNome + ")."}
	return m.propor(ctx, "baixar_lancamento", map[string]any{"tipo": alvo.Tipo, "id": alvo.ID.String(), "campos": map[string]any{}}, extras...)
}

func numeroTexto(n int64) string {
	if n == 0 {
		return ""
	}
	return decimal.NewFromInt(n).String()
}

// ---------- estoque ----------

func (m *mod) ajustarEstoque(ctx context.Context, c *CmdModulo) error {
	q, ok := qtdPositiva(c.Quantidade)
	if !ok && c.Acao == "ajustar" {
		d, err := decimal.NewFromString(c.Quantidade)
		if err != nil || d.IsNegative() {
			m.r.dizer("Qual a quantidade?")
			return nil
		}
		q = d
	} else if !ok {
		m.r.dizer("Qual a quantidade? Exemplo: «entrada de 10 arroz».")
		return nil
	}
	it, ok, err := m.produto(ctx, c, "produto", c.Termo)
	if err != nil || !ok {
		return err
	}
	if !m.quantidadeNaUnidade(c, it) {
		return nil
	}
	tipo, delta := c.Acao, q
	var extras []string
	obs := "Lançado pela Conversa"
	if c.Acao == "ajustar" {
		atual := num.DecOuZero(it.Estoque)
		delta = q.Sub(atual)
		if delta.IsZero() {
			m.r.dizer("«" + it.Nome + "» já está com " + br.Quantidade(q.String()) + " " + it.UnidadeSigla + " nesta loja.")
			return nil
		}
		tipo = "entrada"
		if delta.IsNegative() {
			tipo, delta = "saida", delta.Neg()
		}
		obs = "Ajustado pela Conversa para " + br.Quantidade(q.String()) + " (saldo era " + br.Quantidade(atual.String()) + ")"
		extras = append(extras, "Saldo agora: "+br.Quantidade(atual.String())+" "+it.UnidadeSigla+". Depois do ajuste: "+br.Quantidade(q.String())+".")
	} else {
		extras = append(extras, "Saldo agora: "+br.Quantidade(it.Estoque)+" "+it.UnidadeSigla+".")
	}
	// justificativa_pedido nunca aparece no cartão; guarda a loja da proposta para o confirmar conferir (o saldo mostrado é desta loja)
	args := map[string]any{"tipo": tipo, "observacoes": obs, "justificativa_pedido": "loja:" + m.pr.LojaID.String(), "itens": []map[string]any{{"item_id": it.ID.String(), "quantidade": delta.String()}}}
	return m.propor(ctx, "fazer_ajuste_estoque", args, extras...)
}

func (m *mod) saldo(ctx context.Context, c *CmdModulo) error {
	lista, _, err := m.s.itens.Listar(ctx, itens.Produto, itens.Filtro{Q: c.Termo, Page: 1, PerPage: 6, Ativo: "true", LojaID: m.pr.LojaID.String()})
	if err != nil {
		return err
	}
	if len(lista) == 0 {
		m.r.dizer("Nenhum produto encontrado com «" + c.Termo + "».")
		return nil
	}
	m.r.cartao(Cartao{Tipo: TipoProdutos, Titulo: "Estoque nesta loja", Produtos: m.s.produtoCartao(ctx, lista)})
	m.r.dizer("Saldo na loja atual.")
	return nil
}

func (m *mod) transferir(ctx context.Context, c *CmdModulo) error {
	q, ok := qtdPositiva(c.Quantidade)
	if !ok {
		m.r.dizer("Qual a quantidade?")
		return nil
	}
	it, ok, err := m.produto(ctx, c, "produto", c.Termo)
	if err != nil || !ok {
		return err
	}
	if !m.quantidadeNaUnidade(c, it) {
		return nil
	}
	origem := &lojaAchada{id: m.pr.LojaID}
	if c.Origem != "" || c.Fixos["origem"] != "" {
		o, ok, err := m.loja(ctx, c, "origem", c.Origem)
		if err != nil || !ok {
			return err
		}
		origem = o
	}
	dest, ok, err := m.loja(ctx, c, "destino", c.Destino)
	if err != nil || !ok {
		return err
	}
	if origem.id == dest.id {
		m.r.dizer("A loja de origem e a de destino são a mesma.")
		return nil
	}
	args := map[string]any{"loja_origem_id": origem.id.String(), "loja_destino_id": dest.id.String(), "observacoes": "Pedido pela Conversa",
		"itens": []map[string]any{{"item_id": it.ID.String(), "quantidade": q.String()}}}
	var extras []string
	if origem.id == m.pr.LojaID {
		extras = append(extras, "Saldo na loja de origem agora: "+br.Quantidade(it.Estoque)+" "+it.UnidadeSigla+".")
	}
	return m.propor(ctx, "transferir_estoque", args, extras...)
}

// ---------- compras ----------

func (m *mod) cotacao(ctx context.Context, c *CmdModulo) error {
	q, ok := qtdPositiva(c.Quantidade)
	if !ok {
		m.r.dizer("Qual a quantidade?")
		return nil
	}
	if len(c.Fornecedores) == 0 {
		m.r.dizer("Com quais fornecedores? Exemplo: «cotação de 20 arroz com Distribuidora Norte e Mercado Sul».")
		return nil
	}
	it, ok, err := m.produto(ctx, c, "produto", c.Termo)
	if err != nil || !ok {
		return err
	}
	if !m.quantidadeNaUnidade(c, it) {
		return nil
	}
	forn := []map[string]any{}
	for i, nome := range c.Fornecedores {
		campo := "fornecedor" + numeroTexto(int64(i+1))
		p, ok, err := m.pessoa(ctx, c, cadastros.Fornecedor, campo, nome)
		if err != nil || !ok {
			return err
		}
		email, err := m.s.emailDe(ctx, p.id)
		if err != nil {
			return err
		}
		if email == "" {
			m.r.dizer("O fornecedor «" + p.nome + "» não tem e-mail cadastrado, e a cotação envia o link por e-mail. Cadastre o e-mail e solicite novamente.")
			return nil
		}
		forn = append(forn, map[string]any{"fornecedor_id": p.id.String(), "email": email})
	}
	args := map[string]any{"data": br.Hoje(), "fornecedores": forn, "itens": []map[string]any{{"item_id": it.ID.String(), "quantidade": q.String()}}}
	return m.propor(ctx, "criar_cotacao", args, "A cotação fica como rascunho: o link só vai aos fornecedores quando você enviar pela tela de Cotações.")
}

func (s *Service) emailDe(ctx context.Context, id uuid.UUID) (string, error) {
	var e string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(email, '') FROM pessoas WHERE id = $1`, id).Scan(&e)
	})
	return strings.TrimSpace(e), err
}

func (m *mod) pedidoCompra(ctx context.Context, c *CmdModulo) error {
	q, ok := qtdPositiva(c.Quantidade)
	if !ok {
		m.r.dizer("Qual a quantidade?")
		return nil
	}
	it, ok, err := m.produto(ctx, c, "produto", c.Termo)
	if err != nil || !ok {
		return err
	}
	if !m.quantidadeNaUnidade(c, it) {
		return nil
	}
	forn, ok, err := m.pessoa(ctx, c, cadastros.Fornecedor, "fornecedor", c.Pessoa)
	if err != nil || !ok {
		return err
	}
	custo := c.Preco
	extras := []string{}
	// custo-58: quem não vê o custo manda o preço em branco (o cartão não o mostra) e a compra entra com o do cadastro
	if custo == "" && !acesso.Restrito(ctx, acesso.ClasseCusto) {
		if !num.DecOuZero(it.CustoFinal).IsPositive() {
			m.r.dizer("A quanto o «" + it.Nome + "»? Diga o preço, ex.: «… do fornecedor " + forn.nome + " a 12,50».")
			return nil
		}
		custo = num.DecOuZero(it.CustoFinal).StringFixed(2)
		extras = append(extras, "Custo unitário: o do cadastro do produto ("+brl(custo)+"). Diga «a 12,50» para usar outro.")
	}
	// «pedido» = compra numa situação que não lança estoque nem financeiro; quem recebe a mercadoria é o fluxo normal de Compras
	var sit uuid.UUID
	if err := m.s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id FROM situacoes_compra WHERE lancamento = 'nao' ORDER BY (lower(nome) LIKE '%pedido%') DESC, ordem LIMIT 1`).Scan(&sit)
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}); err != nil {
		return err
	}
	if sit == uuid.Nil {
		m.r.dizer("Não há uma situação de compra que não lance estoque nem financeiro (ex.: «Pedido»). Crie uma em Compras › Configurações de compras para a conversa lançar pedidos.")
		return nil
	}
	compra := map[string]any{"fornecedor_id": forn.id.String(), "data_emissao": br.Hoje(), "situacao_id": sit.String(), "forma_pagamento": "avista",
		"itens": []map[string]any{{"item_id": it.ID.String(), "quantidade": q.String(), "custo_unit": custo}}}
	return m.propor(ctx, "lancar_compra", map[string]any{"compra": compra}, extras...)
}

// ---------- agenda ----------

func (m *mod) agendar(ctx context.Context, c *CmdModulo) error {
	if c.SemQuando {
		m.r.dizer("Quando? Diga o dia e a hora, ex.: «" + c.Titulo + " sexta 10h».")
		return nil
	}
	switch c.Acao {
	case "compromisso":
		args := map[string]any{"titulo": c.Titulo, "inicio": c.Inicio}
		if c.DiaTodo {
			args["dia_todo"] = true
		}
		if c.Fim != "" {
			args["fim"] = c.Fim
		}
		return m.propor(ctx, "criar_compromisso", args)
	case "lembrete":
		return m.propor(ctx, "criar_lembrete", map[string]any{"titulo": c.Titulo, "quando": c.Inicio})
	}
	return m.propor(ctx, "criar_tarefa", map[string]any{"titulo": c.Titulo, "prazo": c.Inicio})
}
