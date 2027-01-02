package migracao

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
)

type resultado struct {
	total, criar, atualizar, porNome, ignoradas int
	erros                                       []ErroMigracao
	exemplos                                    []LinhaPreviaMigracao
}

func (r resultado) previa() PreviaMigracao {
	p := PreviaMigracao{Total: r.total, Criar: r.criar, Atualizar: r.atualizar, AtualizarPorNome: r.porNome, Ignoradas: r.ignoradas, ComErro: r.linhasComErro(), Exemplos: r.exemplos, Erros: r.erros}
	if len(p.Erros) > maxTela {
		//texto:ok fatia de ErroMigracao (ROB-33b: não é texto)
		p.Erros = p.Erros[:maxTela]
	}
	if p.Erros == nil {
		p.Erros = []ErroMigracao{}
	}
	if p.Exemplos == nil {
		p.Exemplos = []LinhaPreviaMigracao{}
	}
	return p
}

func (r resultado) linhasComErro() int {
	vistas := map[int]bool{}
	for _, e := range r.erros {
		vistas[e.Linha] = true
	}
	return len(vistas)
}

// somar junta o resultado de um bloco ao do lote.
func (r *resultado) somar(o resultado) {
	r.criar += o.criar
	r.atualizar += o.atualizar
	r.porNome += o.porNome
	r.ignoradas += o.ignoradas
	r.erros = append(r.erros, o.erros...)
	for _, x := range o.exemplos {
		if len(r.exemplos) < exemplos {
			r.exemplos = append(r.exemplos, x)
		}
	}
}

// execucao carrega o que vale para o lote inteiro enquanto as linhas são processadas, bloco a bloco.
type execucao struct {
	s        *Service
	l        lote
	porCampo map[string]string // campo → coluna
	novos    map[string]bool   // pessoas sem documento criadas neste lote (nome em minúsculas): nunca são "atualizadas" por outra linha
	retomado bool
	// vale só para o bloco (a transação) em andamento
	cache *itens.CacheMigracao
	loja  uuid.UUID // saldos
	conta uuid.UUID // contas
	forma uuid.UUID
	plano uuid.UUID
}

func (s *Service) novaExecucao(l lote) *execucao {
	e := &execucao{s: s, l: l, porCampo: map[string]string{}, novos: map[string]bool{}}
	for col, campo := range l.Mapeamento {
		e.porCampo[campo] = col
	}
	return e
}

type processador func(ctx context.Context, tx pgx.Tx, v map[string]string) (acao, ref string, err error)

// bloco processa as linhas [de, ate) numa transação aberta, cada uma no próprio savepoint: uma linha com problema vai para os
// erros e não derruba as outras. Quem chama decide se a transação é confirmada (importação) ou desfeita (prévia).
func (e *execucao) bloco(ctx context.Context, tx pgx.Tx, de, ate int) (resultado, error) {
	l := e.l
	e.cache = itens.NovoCacheMigracao()
	if !e.retomado {
		e.retomado = true
		// retomada depois de uma falha: os nomes sem documento já criados nos blocos anteriores
		for i := 0; de > 0 && i < de && i < len(l.rows); i++ {
			v := e.valores(l.rows[i])
			if v["documento"] == "" && l.Tipo == Pessoas {
				n := v["nome"]
				if n == "" {
					n = v["razao_social"]
				}
				e.novos[strings.ToLower(strings.TrimSpace(n))] = true
			}
		}
	}
	var proc processador
	var err error
	switch l.Tipo {
	case Pessoas:
		return e.blocoPessoas(ctx, tx, de, ate)
	case Itens:
		proc = e.item
	case Saldos:
		proc, err = e.prepararSaldos(ctx, tx)
	case Contas:
		proc, err = e.prepararContas(ctx, tx)
	}
	if err != nil {
		return resultado{}, err
	}
	res := resultado{}
	for i := de; i < ate; i++ {
		linha := i + 2
		v := e.valores(l.rows[i])
		var acao, ref string
		perr := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
			var err error
			acao, ref, err = proc(ctx, sp, v)
			return err
		})
		if db.FalhaDoSavepoint(perr) {
			return res, perr
		}
		if perr != nil {
			acao = "erro"
			if ref == "" {
				ref = refPadrao(v)
			}
			res.erros = append(res.erros, e.errosDe(ctx, linha, ref, perr)...)
		}
		switch acao {
		case "criar":
			res.criar++
		case "atualizar":
			res.atualizar++
		case "atualizar_por_nome":
			res.atualizar++
			res.porNome++
		case "ignorar":
			res.ignoradas++
		}
		if len(res.exemplos) < exemplos {
			res.exemplos = append(res.exemplos, LinhaPreviaMigracao{Linha: linha, Acao: acao, Ref: ref})
		}
	}
	return res, nil
}

func (e *execucao) valores(row []string) map[string]string {
	v := map[string]string{}
	for j, col := range e.l.Colunas {
		if campo, ok := e.l.Mapeamento[col]; ok && j < len(row) {
			v[campo] = strings.TrimSpace(row[j])
			if campo == "ativo" && colunaInativo(col) {
				v[campo] = inverter(v[campo])
			}
		}
	}
	return v
}

func refPadrao(v map[string]string) string {
	for _, k := range []string{"nome", "razao_social", "codigo", "codigo_barras", "numero_documento", "descricao", "pessoa_nome"} {
		if v[k] != "" {
			return v[k]
		}
	}
	return ""
}

var apelidos = map[string]string{"comissao_pct": "comissao", "grupo_id": "grupo", "unidade_id": "unidade", "pessoa_id": "pessoa_nome", "valor": "valor", "plano_conta_id": "descricao"}

const msgOrigem = "A origem é um número de 0 a 8 (ou \"N - descrição\")."

// camposDaLista traduz o erro de um item de lista do service («precos[0].valor») no campo do catálogo que o preencheu (ROB-142).
var camposDaLista = map[string]map[string]string{
	"precos":   {"valor": "valor_venda"},
	"contatos": {"nome": "contato_nome", "valor": "contato_valor"},
}

// errosDe traduz o erro do service em linhas do relatório, apontando a coluna da planilha ligada ao campo.
func (e *execucao) errosDe(ctx context.Context, linha int, ref string, err error) []ErroMigracao {
	if ae, ok := apperr.As(err); ok && len(ae.Fields) > 0 {
		chaves := make([]string, 0, len(ae.Fields))
		for k := range ae.Fields {
			chaves = append(chaves, k)
		}
		sort.Strings(chaves)
		out := make([]ErroMigracao, 0, len(chaves))
		for _, k := range chaves {
			campo := k
			if i := strings.LastIndex(campo, "."); i >= 0 {
				campo = campo[i+1:]
			}
			if i := strings.Index(campo, "["); i >= 0 {
				campo = campo[:i]
			}
			lista, _, _ := strings.Cut(k, "[")
			if a, ok := camposDaLista[lista][campo]; ok {
				campo = a
			} else if a, ok := apelidos[campo]; ok {
				campo = a
			}
			out = append(out, ErroMigracao{Linha: linha, Coluna: e.porCampo[campo], Campo: campo, Mensagem: ae.Fields[k], Ref: ref})
		}
		return out
	}
	if ae, ok := apperr.As(err); ok {
		return []ErroMigracao{{Linha: linha, Mensagem: ae.Msg, Ref: ref}}
	}
	// erro de infraestrutura (banco, por exemplo): o detalhe fica no log, o relatório leva só um aviso
	slog.ErrorContext(ctx, "migração: erro inesperado em uma linha", "lote", e.l.ID, "linha", linha, "err", err)
	return []ErroMigracao{{Linha: linha, Mensagem: "Não foi possível salvar esta linha (erro inesperado). Tente novamente; se o erro persistir, avise o suporte.", Ref: ref}}
}

// campoInvalido devolve o erro de campo para um valor que não é número ou data.
func campoInvalido(campo, valor, o string) error {
	return apperr.Invalid(map[string]string{campo: fmt.Sprintf("\"%s\" não é %s válido.", valor, o)})
}

// ---------- Pessoas ----------

// entradaPessoa monta a pessoa da linha (valores já nos campos do Nitrous).
func (e *execucao) entradaPessoa(v map[string]string) (cadastros.PessoaInput, error) {
	if v["nome"] == "" {
		v["nome"] = v["razao_social"]
	}
	d, ok := cadastros.DataNascimentoDaPlanilha(v["data_nascimento"])
	if !ok {
		return cadastros.PessoaInput{}, campoInvalido("data_nascimento", v["data_nascimento"], "uma data")
	}
	v["data_nascimento"] = d
	in := cadastros.PessoaDeCampos(v)
	if a := simNao(v["ativo"]); a != nil {
		in.Ativo = a
	}
	if v["contato_valor"] != "" {
		in.Contatos = []cadastros.Contato{{Nome: v["contato_nome"], Valor: v["contato_valor"]}}
	}
	return in, nil
}

type linhaPessoa struct {
	linha int
	ref   string
	plano *cadastros.PlanoPessoa
	erro  error
}

// blocoPessoas processa as linhas [de, ate) em lote: consulta uma vez o que as linhas precisam, planeja todas na memória,
// reserva os códigos de uma vez e grava cada linha num envio só (com savepoint próprio).
func (e *execucao) blocoPessoas(ctx context.Context, tx pgx.Tx, de, ate int) (resultado, error) {
	papel := cadastros.Papel(e.l.Parametros.Papel)
	linhas := make([]linhaPessoa, 0, ate-de)
	var ins []cadastros.PessoaInput
	idx := map[int]int{}
	for i := de; i < ate; i++ {
		v := e.valores(e.l.rows[i])
		lp := linhaPessoa{linha: i + 2, ref: refPadrao(v)}
		in, err := e.entradaPessoa(v)
		if err != nil {
			lp.erro = err
		} else {
			lp.ref = in.Nome
			idx[len(linhas)] = len(ins)
			ins = append(ins, in)
		}
		linhas = append(linhas, lp)
	}
	lote, ctx, err := e.s.cad.PrepararLote(ctx, tx, papel, ins, e.novos)
	if err != nil {
		return resultado{}, err
	}
	var planos []*cadastros.PlanoPessoa
	for i := range linhas {
		k, ok := idx[i]
		if !ok {
			continue
		}
		p, err := lote.Planejar(ctx, tx, ins[k])
		linhas[i].plano, linhas[i].erro = p, err
		if err == nil {
			planos = append(planos, p)
		}
	}
	if err := lote.ReservarCodigos(ctx, tx, planos); err != nil {
		return resultado{}, err
	}
	falhas := lote.ExecutarTodos(ctx, tx, planos)
	porPlano := map[*cadastros.PlanoPessoa]error{}
	for i, p := range planos {
		porPlano[p] = falhas[i]
	}
	res := resultado{}
	for _, lp := range linhas {
		acao := "erro"
		if lp.erro == nil {
			lp.erro = porPlano[lp.plano]
		}
		if lp.erro != nil {
			res.erros = append(res.erros, e.errosDe(ctx, lp.linha, lp.ref, lp.erro)...)
		} else {
			switch {
			case lp.plano.Criada:
				acao = "criar"
				res.criar++
			case lp.plano.PorNome:
				acao = "atualizar_por_nome"
				res.atualizar++
				res.porNome++
			default:
				acao = "atualizar"
				res.atualizar++
			}
		}
		if len(res.exemplos) < exemplos {
			res.exemplos = append(res.exemplos, LinhaPreviaMigracao{Linha: lp.linha, Acao: acao, Ref: lp.ref})
		}
	}
	return res, nil
}

func acaoDe(criada bool) string {
	if criada {
		return "criar"
	}
	return "atualizar"
}

// ---------- Itens ----------

func (e *execucao) item(ctx context.Context, tx pgx.Tx, v map[string]string) (string, string, error) {
	tipo := itens.Tipo(e.l.Parametros.TipoItem)
	f := apperr.Fields{}
	num := func(campo string) string {
		n, ok := decimalDe(v[campo])
		if !ok {
			f.Add(campo, fmt.Sprintf("\"%s\" não é um número válido.", v[campo]))
		}
		return n
	}
	in := itens.ItemInput{Nome: v["nome"], Codigo: v["codigo"], CodigoBarras: v["codigo_barras"], Custo: num("custo"), ComissaoPct: num("comissao"),
		Descricao: v["descricao"], NCM: v["ncm"], CEST: v["cest"], PesoBruto: num("peso_bruto"), PesoLiquido: num("peso_liquido")}
	venda := num("valor_venda")
	if o := strings.TrimSpace(v["origem"]); o != "" {
		if n, ok := itens.OrigemDaPlanilha(o); !ok {
			f.Add("origem", msgOrigem)
		} else {
			in.Origem = &n
		}
	}
	if a := simNao(v["ativo"]); a != nil {
		in.Ativo = a
	}
	if err := f.Err(); err != nil {
		return "", in.Nome, err
	}
	// A chave natural do item é o código ou o código de barras: sem nenhum dos dois, cada reimportação criaria uma duplicata.
	if strings.TrimSpace(in.Codigo) == "" && (strings.TrimSpace(in.CodigoBarras) == "" || strings.EqualFold(strings.TrimSpace(in.CodigoBarras), "SEM GTIN")) {
		return "", in.Nome, apperr.Invalid(map[string]string{"codigo": "Sem código nem código de barras: não é possível reimportar com segurança. Informe o código do produto na planilha."})
	}
	criado, _, err := e.s.it.UpsertTx(ctx, tx, tipo, itens.LinhaMigracao{In: in, Grupo: v["grupo"], Unidade: v["unidade"], ValorVenda: venda}, e.cache)
	if err != nil {
		return "", in.Nome, err
	}
	return acaoDe(criado), in.Nome, nil
}

// ---------- Saldos de estoque ----------

func (e *execucao) prepararSaldos(ctx context.Context, tx pgx.Tx) (processador, error) {
	e.loja, _ = lojaDoSaldo(ctx, e.l)
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lojas WHERE id = $1 AND ativo)`, e.loja).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
	}
	return e.saldo, nil
}

// saldo entra pelo movimento de estoque (origem "migracao"): o histórico mostra de onde veio, e o saldo nunca é gravado direto.
func (e *execucao) saldo(ctx context.Context, tx pgx.Tx, v map[string]string) (string, string, error) {
	ref := v["codigo"]
	if ref == "" {
		ref = v["codigo_barras"]
	}
	if v["nome"] != "" {
		ref = v["nome"]
	}
	qtdTxt, ok := decimalDe(v["quantidade"])
	if !ok || qtdTxt == "" {
		return "", ref, campoInvalido("quantidade", v["quantidade"], "uma quantidade")
	}
	qtd := decimal.RequireFromString(qtdTxt)
	if qtd.IsNegative() {
		return "", ref, apperr.Invalid(map[string]string{"quantidade": "Saldo negativo não é migrado; corrija na planilha ou ajuste o estoque depois."})
	}
	custoTxt, ok := decimalDe(v["custo"])
	if !ok {
		return "", ref, campoInvalido("custo", v["custo"], "um valor")
	}
	id, nome, achou, err := itens.ProdutoPorChave(ctx, tx, v["codigo"], "")
	if err == nil && !achou && v["codigo_barras"] != "" {
		id, nome, achou, err = itens.ProdutoPorChave(ctx, tx, "", v["codigo_barras"])
	}
	if err != nil {
		return "", ref, err
	}
	if !achou {
		return "", ref, apperr.Invalid(map[string]string{"codigo": "Produto não encontrado. Importe os produtos antes dos saldos."})
	}
	ref = nome
	if qtd.IsZero() {
		return "ignorar", ref, nil
	}
	var jaMigrado bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM estoque_movimentos WHERE item_id = $1 AND loja_id = $2 AND origem = 'migracao')`, id, e.loja).Scan(&jaMigrado); err != nil {
		return "", ref, err
	}
	if jaMigrado {
		return "", ref, apperr.Invalid(map[string]string{"codigo": "Este produto já tem saldo migrado nesta loja (nesta planilha ou antes)."})
	}
	custo := decimal.Zero
	informado := custoTxt != "" // o custo veio da planilha (o da loja); sem ele a entrada usa o do cadastro e a loja segue nele
	if informado {
		custo = decimal.RequireFromString(custoTxt)
	} else if err := tx.QueryRow(ctx, `SELECT custo FROM itens WHERE id = $1`, id).Scan(&custo); err != nil {
		return "", ref, err
	}
	// o saldo entra com a data de hoje: período de estoque fechado recusa só esta linha (com erro no relatório)
	if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
		return "", ref, err
	}
	lote := e.l.ID
	if err := entradaSaldoMigrado(ctx, tx, e.loja, id, qtd, custo, informado, lote, "Saldo migrado do GestãoClick", "Custo migrado do GestãoClick"); err != nil {
		return "", ref, err
	}
	return "criar", ref, nil
}

// entradaSaldoMigrado lança o saldo inicial de um item numa loja e, quando o custo veio da origem (planilha ou API), dá esse custo à
// loja (DefinirCustoInicial). Único caminho dos dois importadores de saldo, para a planilha e a API não divergirem.
func entradaSaldoMigrado(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, qtd, custo decimal.Decimal, informado bool, origemID uuid.UUID, desc, descCusto string) error {
	if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: loja, ItemID: item, Tipo: movimento.Entrada, Qtd: qtd, Custo: custo, Origem: "migracao", OrigemID: &origemID, Desc: desc}); err != nil {
		return err
	}
	if informado {
		return movimento.DefinirCustoInicial(ctx, tx, loja, item, custo, movimento.Mudanca{OrigemID: &origemID, Desc: descCusto})
	}
	return nil
}

// ---------- Contas em aberto ----------

func (e *execucao) prepararContas(ctx context.Context, tx pgx.Tx) (processador, error) {
	p := e.l.Parametros
	pr := authctx.Atual(ctx)
	if p.ContaBancariaID != nil {
		e.conta = *p.ContaBancariaID
	} else if err := tx.QueryRow(ctx, `SELECT c.id FROM contas_bancarias c JOIN conta_bancaria_lojas l ON l.conta_id = c.id WHERE l.loja_id = $1 AND c.ativo ORDER BY c.created_at LIMIT 1`, pr.LojaID).Scan(&e.conta); err != nil {
		return nil, apperr.Invalid(map[string]string{"conta_bancaria_id": "Escolha a conta bancária dos lançamentos."})
	}
	if p.FormaPagamentoID != nil {
		e.forma = *p.FormaPagamentoID
	} else if err := tx.QueryRow(ctx, `SELECT id FROM formas_pagamento WHERE ativo AND disponivel_em IN ('pagar_receber', $1) ORDER BY ordem, nome LIMIT 1`, p.TipoConta).Scan(&e.forma); err != nil {
		return nil, apperr.Invalid(map[string]string{"forma_pagamento_id": "Escolha a forma de pagamento dos lançamentos."})
	}
	if p.PlanoContaID != nil {
		e.plano = *p.PlanoContaID
	} else {
		codigo := map[string]string{"receber": "2.1.1", "pagar": "1.2.2"}[p.TipoConta]
		if err := tx.QueryRow(ctx, `SELECT id FROM plano_contas WHERE codigo = $1 AND nivel = 3 AND ativo`, codigo).Scan(&e.plano); err != nil {
			return nil, apperr.Invalid(map[string]string{"plano_conta_id": "Escolha a conta do plano de contas dos lançamentos."})
		}
	}
	return e.contaAberta, nil
}

func (e *execucao) contaAberta(ctx context.Context, tx pgx.Tx, v map[string]string) (string, string, error) {
	tipo := e.l.Parametros.TipoConta
	ref := v["numero_documento"]
	if ref == "" {
		ref = v["descricao"]
	}
	f := apperr.Fields{}
	valorTxt, ok := decimalDe(v["valor"])
	switch {
	case !ok:
		f.Add("valor", fmt.Sprintf("\"%s\" não é um valor válido.", v["valor"]))
	case valorTxt == "" || !decimal.RequireFromString(valorTxt).IsPositive():
		f.Add("valor", num.MsgValorPositivo)
	}
	venc, ok := dataDe(v["vencimento"])
	if !ok || venc == "" {
		f.Add("vencimento", fmt.Sprintf("\"%s\" não é uma data válida (use dd/mm/aaaa).", v["vencimento"]))
	}
	comp, ok := dataDe(v["competencia"])
	if !ok {
		f.Add("competencia", fmt.Sprintf("\"%s\" não é uma data válida (use dd/mm/aaaa).", v["competencia"]))
	}
	if err := f.Err(); err != nil {
		return "", ref, err
	}
	if comp == "" {
		comp = venc
	}
	var pessoa *uuid.UUID
	if v["pessoa_documento"] != "" || v["pessoa_nome"] != "" {
		papeis := []cadastros.Papel{cadastros.Cliente}
		if tipo == "pagar" {
			papeis = []cadastros.Papel{cadastros.Fornecedor, cadastros.Transportadora}
		}
		for _, p := range papeis {
			id, achou, err := cadastros.PessoaPorChave(ctx, tx, p, v["pessoa_documento"], v["pessoa_nome"])
			if err != nil {
				return "", ref, err
			}
			if achou {
				pessoa = &id
				break
			}
		}
		if pessoa == nil {
			campo := "pessoa_nome"
			if v["pessoa_documento"] != "" {
				campo = "pessoa_documento"
			}
			return "", ref, apperr.Invalid(map[string]string{campo: "Cliente ou fornecedor não encontrado. Importe os cadastros antes das contas."})
		}
	}
	desc := strings.TrimSpace(v["descricao"])
	if n := v["numero_documento"]; n != "" {
		desc = strings.TrimSpace("Doc. " + n + " " + desc)
	}
	if desc == "" {
		desc = "Conta migrada do GestãoClick"
	}
	if r := []rune(desc); len(r) > 200 {
		desc = string(r[:200])
	}
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM lancamentos WHERE tipo = $1 AND vencimento = $2::date AND valor = $3::numeric AND pessoa_id IS NOT DISTINCT FROM $4
		AND descricao = $5 AND loja_id = $6 AND deleted_at IS NULL AND cancelado_em IS NULL)`, tipo, venc, valorTxt, pessoa, desc, authctx.Atual(ctx).LojaID).Scan(&existe); err != nil {
		return "", ref, err
	}
	if existe {
		return "", ref, apperr.Invalid(map[string]string{"numero_documento": "Já existe uma conta igual (mesma descrição, vencimento, valor e pessoa) nesta planilha ou antes."})
	}
	obs := "Migrado do GestãoClick"
	if v["observacao"] != "" {
		obs += ". " + v["observacao"]
	}
	pago := false
	_, err := e.s.fin.CriarEmTx(ctx, tx, tipo, financeiro.LancamentoInput{Descricao: desc, Competencia: comp, Vencimento: venc, Valor: valorTxt, PessoaID: pessoa, PlanoContaID: &e.plano,
		FormaPagamentoID: e.forma, ContaBancariaID: e.conta, Observacao: obs, Pago: &pago})
	if err != nil {
		return "", ref, err
	}
	return "criar", ref, nil
}
