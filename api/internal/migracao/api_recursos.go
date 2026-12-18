package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	pt "nitrous/api/internal/platform/texto"
)

// Cada recurso do GestãoClick: de onde vem (rota da API oficial), se é por loja, e como vira registro do Nitrous.
// Cadastros passam pelos mesmos services da migração por planilha (UpsertTx), o estoque pelo movimento com origem
// «migracao», as contas em aberto pelo financeiro (CriarEmTx). O histórico só é guardado para consulta: não move estoque,
// não lança financeiro e não emite nota (migracao_gc_historico).

// RecursoGC descreve um recurso para a tela e para os agentes.
type RecursoGC struct {
	Chave     string   `json:"chave"`
	Titulo    string   `json:"titulo"`
	Grupo     string   `json:"grupo" enum:"cadastros,estoque,contas,historico"`
	PorLoja   bool     `json:"por_loja" doc:"Lido loja a loja (só as lojas ligadas no mapa)"`
	Depende   []string `json:"depende" doc:"Recursos que precisam ter rodado antes (na mesma execução ou numa anterior)"`
	Descricao string   `json:"descricao"`
}

type unidadeGC struct {
	lojaGC string
	loja   uuid.UUID
	q      url.Values
}

type resultadoGC struct {
	acao string // criar, atualizar, ignorar
	id   uuid.UUID
	ref  string
}

// errDependencia: o registro aponta para outro que ainda não foi migrado (a prévia conta à parte).
type errDependencia struct{ msg string }

func (e errDependencia) Error() string { return e.msg }

type procGC func(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error)

type defRecurso struct {
	RecursoGC
	caminho string
	// unico: depois de migrado, nunca mais é tocado (estoque, contas, histórico). Sem ele, o registro que mudou no
	// GestãoClick atualiza o do Nitrous; o que não mudou é ignorado.
	unico  bool
	perms  []string
	query  []url.Values // uma unidade por variação de consulta (ex.: vendas e vendas de balcão)
	datas  string       // "periodo": data_inicio/data_fim do histórico; "aberto": período largo; "janelas": 12 meses por vez
	proc   procGC
	extern func(raw json.RawMessage, u unidadeGC) string
}

func v(pares ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(pares); i += 2 {
		q.Set(pares[i], pares[i+1])
	}
	return q
}

var catalogoGC = []defRecurso{
	{RecursoGC: RecursoGC{Chave: "categorias", Titulo: "Categorias (grupos de produtos)", Grupo: "cadastros", Descricao: "Os grupos de produtos, pelo nome."},
		caminho: "grupos_produtos", perms: []string{"itens.auxiliares.criar"}, proc: procCategoria},
	{RecursoGC: RecursoGC{Chave: "clientes", Titulo: "Clientes", Grupo: "cadastros", Descricao: "CPF/CNPJ, inscrições, contatos e endereço."},
		caminho: "clientes", perms: []string{"cadastros.clientes.criar", "cadastros.clientes.editar"}, proc: procPessoa(cadastros.Cliente)},
	{RecursoGC: RecursoGC{Chave: "fornecedores", Titulo: "Fornecedores", Grupo: "cadastros", Descricao: "CPF/CNPJ, inscrições, contatos e endereço."},
		caminho: "fornecedores", perms: []string{"cadastros.fornecedores.criar", "cadastros.fornecedores.editar"}, proc: procPessoa(cadastros.Fornecedor)},
	{RecursoGC: RecursoGC{Chave: "transportadoras", Titulo: "Transportadoras", Grupo: "cadastros", Descricao: "CPF/CNPJ, inscrições, contatos e endereço."},
		caminho: "transportadoras", perms: []string{"cadastros.transportadoras.criar", "cadastros.transportadoras.editar"}, proc: procPessoa(cadastros.Transportadora)},
	{RecursoGC: RecursoGC{Chave: "funcionarios", Titulo: "Funcionários e vendedores", Grupo: "cadastros", Descricao: "Só a ficha, sem acesso ao sistema; ficam nas lojas do mapa."},
		caminho: "funcionarios", perms: []string{"cadastros.funcionarios.criar"}, proc: procFuncionario},
	{RecursoGC: RecursoGC{Chave: "produtos", Titulo: "Produtos", Grupo: "cadastros", Depende: []string{"categorias"}, Descricao: "Código, código de barras, variações, NCM, CEST, custo e preço de venda."},
		caminho: "produtos", perms: []string{"itens.produtos.criar", "itens.produtos.editar"}, proc: procProduto},
	{RecursoGC: RecursoGC{Chave: "servicos", Titulo: "Serviços", Grupo: "cadastros", Descricao: "Código, nome e valor."},
		caminho: "servicos", perms: []string{"itens.servicos.criar", "itens.servicos.editar"}, proc: procServico},
	{RecursoGC: RecursoGC{Chave: "estoque", Titulo: "Estoque por loja", Grupo: "estoque", PorLoja: true, Depende: []string{"produtos"}, Descricao: "O saldo de hoje de cada produto e variação, como entrada de migração."},
		caminho: "relatorios/estoque", unico: true, perms: []string{"estoque.ajustes.criar"}, proc: procEstoque, extern: externoEstoque},
	{RecursoGC: RecursoGC{Chave: "contas_receber", Titulo: "Contas a receber em aberto", Grupo: "contas", PorLoja: true, Depende: []string{"clientes"}, Descricao: "Viram contas a receber do Nitrous, em aberto, na loja do mapa."},
		caminho: "recebimentos", unico: true, perms: []string{"financeiro.receber.criar"}, query: []url.Values{v("liquidado", "ab")}, datas: "aberto", proc: procContaAberta("receber")},
	{RecursoGC: RecursoGC{Chave: "contas_pagar", Titulo: "Contas a pagar em aberto", Grupo: "contas", PorLoja: true, Depende: []string{"fornecedores"}, Descricao: "Viram contas a pagar do Nitrous, em aberto, na loja do mapa."},
		caminho: "pagamentos", unico: true, perms: []string{"financeiro.pagar.criar"}, query: []url.Values{v("liquidado", "ab")}, datas: "aberto", proc: procContaAberta("pagar")},
	{RecursoGC: RecursoGC{Chave: "vendas", Titulo: "Histórico de vendas", Grupo: "historico", PorLoja: true, Descricao: "Vendas de produto, de serviço e de balcão, só para consulta (sem mexer no estoque nem no financeiro)."},
		caminho: "vendas", unico: true, query: []url.Values{v(), v("tipo", "vendas_balcao")}, datas: "periodo", proc: procHistorico("venda")},
	{RecursoGC: RecursoGC{Chave: "orcamentos", Titulo: "Histórico de orçamentos", Grupo: "historico", PorLoja: true, Descricao: "Só para consulta."},
		caminho: "orcamentos", unico: true, datas: "periodo", proc: procHistorico("orcamento")},
	{RecursoGC: RecursoGC{Chave: "compras", Titulo: "Histórico de compras", Grupo: "historico", PorLoja: true, Descricao: "Compras de produtos e de serviços, só para consulta (sem entrada de estoque nem contas)."},
		caminho: "compras", unico: true, query: []url.Values{v("tipo", "P"), v("tipo", "S")}, datas: "periodo", proc: procHistorico("compra")},
	{RecursoGC: RecursoGC{Chave: "nfe", Titulo: "NF-e emitidas", Grupo: "historico", PorLoja: true, Descricao: "Número, chave, destinatário, valor e situação. A API não entrega o XML: importe os XMLs no Fiscal e eles se ligam pela chave."},
		caminho: "notas_fiscais_produtos", unico: true, datas: "periodo", proc: procHistorico("nfe")},
	{RecursoGC: RecursoGC{Chave: "nfce", Titulo: "NFC-e emitidas", Grupo: "historico", PorLoja: true, Descricao: "Número, chave, consumidor, valor e situação (o XML vem pela importação do Fiscal)."},
		caminho: "notas_fiscais_consumidores", unico: true, datas: "periodo", proc: procHistorico("nfce")},
	{RecursoGC: RecursoGC{Chave: "nfse", Titulo: "NFS-e emitidas", Grupo: "historico", PorLoja: true, Descricao: "Número, RPS, tomador, valor e situação."},
		caminho: "notas_fiscais_servicos", unico: true, datas: "periodo", proc: procHistorico("nfse")},
	{RecursoGC: RecursoGC{Chave: "notas_entrada", Titulo: "Notas recebidas (entrada)", Grupo: "historico", PorLoja: true, Descricao: "As notas de compra recebidas no GestãoClick, só para consulta (o XML vem pela importação do Fiscal)."},
		caminho: "notas_fiscais_compras", unico: true, datas: "janelas", proc: procHistorico("nfe_entrada")},
	{RecursoGC: RecursoGC{Chave: "recebimentos_quitados", Titulo: "Recebimentos quitados", Grupo: "historico", PorLoja: true, Descricao: "O financeiro já recebido, só para consulta (não entra no saldo das contas nem na DRE)."},
		caminho: "recebimentos", unico: true, query: []url.Values{v("liquidado", "pg")}, datas: "periodo", proc: procHistorico("recebimento")},
	{RecursoGC: RecursoGC{Chave: "pagamentos_quitados", Titulo: "Pagamentos quitados", Grupo: "historico", PorLoja: true, Descricao: "O financeiro já pago, só para consulta (não entra no saldo das contas nem na DRE)."},
		caminho: "pagamentos", unico: true, query: []url.Values{v("liquidado", "pg")}, datas: "periodo", proc: procHistorico("pagamento")},
}

func defDe(chave string) (defRecurso, bool) {
	for _, d := range catalogoGC {
		if d.Chave == chave {
			return d, true
		}
	}
	return defRecurso{}, false
}

func tituloDe(chave string) string {
	if d, ok := defDe(chave); ok {
		return d.Titulo
	}
	return chave
}

// recursosEmOrdem devolve os recursos escolhidos na ordem das dependências (a do catálogo).
func recursosEmOrdem(escolhidos []string) []defRecurso {
	quer := map[string]bool{}
	for _, c := range escolhidos {
		quer[c] = true
	}
	out := []defRecurso{}
	for _, d := range catalogoGC {
		if quer[d.Chave] {
			out = append(out, d)
		}
	}
	return out
}

// RecursosGC lista o que dá para migrar, na ordem em que roda.
func (s *Service) RecursosGC() []RecursoGC {
	out := make([]RecursoGC, 0, len(catalogoGC))
	for _, d := range catalogoGC {
		r := d.RecursoGC
		if r.Depende == nil {
			r.Depende = []string{}
		}
		out = append(out, r)
	}
	return out
}

// unidades é a lista de consultas de um recurso: uma por loja do mapa (se for por loja), por variação e por janela de datas.
func (d defRecurso) unidades(o OpcoesGC, mapa map[string]uuid.UUID, hoje time.Time) []unidadeGC {
	lojas := []string{""}
	if d.PorLoja {
		lojas = lojas[:0]
		for k := range mapa {
			lojas = append(lojas, k)
		}
		sort.Strings(lojas)
	}
	variacoes := d.query
	if len(variacoes) == 0 {
		variacoes = []url.Values{v()}
	}
	ate := hoje.Format("2006-01-02")
	var janelas [][2]string
	switch d.datas {
	case "periodo":
		if o.HistoricoDesde != "" {
			janelas = [][2]string{{o.HistoricoDesde, ate}}
		} else {
			janelas = [][2]string{{"", ""}}
		}
	case "aberto":
		janelas = [][2]string{{"2000-01-01", "2099-12-31"}}
	case "janelas":
		desde := o.HistoricoDesde
		if desde == "" {
			desde = "2015-01-01"
		}
		ini := br.DataISOOu(desde, time.Date(2015, 1, 1, 0, 0, 0, 0, time.UTC))
		for !ini.After(hoje) {
			fim := ini.AddDate(1, 0, -1)
			if fim.After(hoje) {
				fim = hoje
			}
			janelas = append(janelas, [2]string{ini.Format("2006-01-02"), fim.Format("2006-01-02")})
			ini = fim.AddDate(0, 0, 1)
		}
	default:
		janelas = [][2]string{{"", ""}}
	}
	out := []unidadeGC{}
	for _, l := range lojas {
		for _, base := range variacoes {
			for _, j := range janelas {
				q := cloneQ(base)
				u := unidadeGC{lojaGC: l, q: q}
				if l != "" {
					q.Set("loja_id", l)
					u.loja = mapa[l]
				}
				if j[0] != "" {
					q.Set("data_inicio", j[0])
					q.Set("data_fim", j[1])
				}
				out = append(out, u)
			}
		}
	}
	return out
}

func cloneQ(q url.Values) url.Values {
	out := url.Values{}
	for k, vs := range q {
		out[k] = append([]string(nil), vs...)
	}
	return out
}

func externoPadrao(raw json.RawMessage, _ unidadeGC) string {
	var x struct {
		ID gc.Txt `json:"id"`
	}
	_ = json.Unmarshal(raw, &x) //json:ok item cru da API do GestãoClick, não coluna do banco: sem id vira «sem externo» e a linha é tratada como nova
	return x.ID.S()
}

func externoEstoque(raw json.RawMessage, u unidadeGC) string {
	var x gc.EstoqueItem
	_ = json.Unmarshal(raw, &x) //json:ok item cru da API do GestãoClick, não coluna do banco: sem produto vira «sem externo»
	if x.ProdutoID == "" {
		return ""
	}
	return x.ProdutoID.S() + "|" + strings.ToLower(x.Variacao.S()) + "@" + u.lojaGC
}

func (d defRecurso) externo(raw json.RawMessage, u unidadeGC) string {
	if d.extern != nil {
		return d.extern(raw, u)
	}
	return externoPadrao(raw, u)
}

// ---------- Valores da API (ponto decimal, datas AAAA-MM-DD) ----------

// numAPI lê um número da API: ponto decimal ("80.0000"); vazio vira "".
func numAPI(t gc.Txt) (string, bool) {
	s := strings.TrimSpace(t.S())
	if s == "" {
		return "", true
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		if x, ok := decimalDe(s); ok { // por via das dúvidas, o formato brasileiro
			return x, true
		}
		return "", false
	}
	return d.String(), true
}

func decAPI(t gc.Txt) decimal.Decimal {
	s, ok := numAPI(t)
	if !ok || s == "" {
		return decimal.Zero
	}
	return decimal.RequireFromString(s)
}

// dataAPI aceita AAAA-MM-DD (com ou sem hora) e DD/MM/AAAA; vazio ou 0000-00-00 vira "".
func dataAPI(t gc.Txt) string {
	s := strings.TrimSpace(t.S())
	if s == "" || strings.HasPrefix(s, "0000") {
		return ""
	}
	if len(s) >= 10 && s[4] == '-' {
		if _, ok := br.DataISO(s[:10]); ok {
			return s[:10]
		}
	}
	if d, ok := dataDe(s); ok {
		return d
	}
	return ""
}

func ctxLoja(ctx context.Context, loja uuid.UUID) context.Context {
	if loja == uuid.Nil {
		return ctx
	}
	pr := authctx.Atual(ctx)
	pr.LojaID = loja
	return authctx.With(ctx, pr)
}

func inesperado() error { return apperr.InvalidMsg("Registro em formato inesperado.") }

// ---------- Processadores ----------

func procCategoria(ctx context.Context, tx pgx.Tx, r *rodada, _ unidadeGC, raw json.RawMessage) (resultadoGC, error) {
	var g gc.Grupo
	if err := gc.Decodificar(raw, &g); err != nil {
		return resultadoGC{}, inesperado()
	}
	if g.Nome == "" {
		return resultadoGC{ref: g.ID.S(), acao: "ignorar"}, nil
	}
	id, err := r.cache.Grupo(ctx, tx, g.Nome.S())
	if err != nil || id == nil {
		return resultadoGC{ref: g.Nome.S()}, err
	}
	return resultadoGC{acao: "criar", id: *id, ref: g.Nome.S()}, nil
}

func procPessoa(papel cadastros.Papel) procGC {
	return func(ctx context.Context, tx pgx.Tx, r *rodada, _ unidadeGC, raw json.RawMessage) (resultadoGC, error) {
		var p gc.Pessoa
		if err := gc.Decodificar(raw, &p); err != nil {
			return resultadoGC{}, inesperado()
		}
		doc := p.CNPJ.S()
		if br.Digits(doc) == "" {
			doc = p.CPF.S()
		}
		tipo := strings.ToUpper(p.TipoPessoa.S())
		if tipo == "ES" {
			tipo = "EX"
		}
		campos := map[string]string{"nome": p.Nome.S(), "razao_social": p.RazaoSocial.S(), "documento": doc, "rg": p.RG.S(), "ie": p.InscricaoEstadual.S(),
			"im": p.InscricaoMunicipal.S(), "email": p.Email.S(), "telefone": p.Telefone.S(), "celular": p.Celular.S(), "tipo_pessoa": tipo, "observacoes": p.Observacoes.S()}
		if d := dataAPI(p.DataNascimento); d != "" {
			campos["data_nascimento"] = d
		}
		if len(p.Enderecos) > 0 {
			e := p.Enderecos[0].Endereco
			campos["cep"], campos["logradouro"], campos["numero"], campos["complemento"] = e.CEP.S(), e.Logradouro.S(), e.Numero.S(), e.Complemento.S()
			campos["bairro"], campos["cidade"], campos["uf"] = e.Bairro.S(), e.NomeCidade.S(), e.Estado.S()
		}
		in := cadastros.PessoaDeCampos(campos)
		if p.Ativo != "" {
			a := p.Ativo.Bool()
			in.Ativo = &a
		}
		for _, c := range p.Contatos {
			if c.Contato.Contato != "" {
				in.Contatos = append(in.Contatos, cadastros.Contato{Nome: c.Contato.Nome.S(), Valor: c.Contato.Contato.S()})
			}
		}
		res, err := r.s.cad.UpsertTx(ctx, tx, papel, in, r.novos)
		if err != nil {
			return resultadoGC{ref: in.Nome}, err
		}
		return resultadoGC{acao: acaoDe(res.Criada), id: res.ID, ref: in.Nome}, nil
	}
}

func procFuncionario(ctx context.Context, tx pgx.Tx, r *rodada, _ unidadeGC, raw json.RawMessage) (resultadoGC, error) {
	var f gc.Funcionario
	if err := gc.Decodificar(raw, &f); err != nil {
		return resultadoGC{}, inesperado()
	}
	cel := f.Celular.S()
	if cel == "" {
		cel = f.Celular1.S()
	}
	id, criado, err := r.s.cad.FuncionarioMigracaoTx(ctx, tx, cadastros.FuncionarioMigracao{Nome: f.Nome.S(), CPF: f.CPF.S(), Email: f.Email.S(), Telefone: f.Telefone.S(),
		Celular: cel, Ativo: f.Ativo == "" || f.Ativo.Bool(), Lojas: r.lojas})
	if err != nil {
		return resultadoGC{ref: f.Nome.S()}, err
	}
	acao := "criar"
	if !criado {
		acao = "ignorar" // a ficha que já existe fica como está
	}
	return resultadoGC{acao: acao, id: id, ref: f.Nome.S()}, nil
}

func procProduto(ctx context.Context, tx pgx.Tx, r *rodada, _ unidadeGC, raw json.RawMessage) (resultadoGC, error) {
	var p gc.Produto
	if err := gc.Decodificar(raw, &p); err != nil {
		return resultadoGC{}, inesperado()
	}
	ref := p.Nome.S()
	f := apperr.Fields{}
	num := func(campo string, t gc.Txt) string {
		n, ok := numAPI(t)
		if !ok {
			f.Add(campo, fmt.Sprintf("\"%s\" não é um número válido.", t))
		}
		return n
	}
	codigo := p.CodigoInterno.S()
	if codigo == "" && (p.CodigoBarra == "" || strings.EqualFold(p.CodigoBarra.S(), "SEM GTIN")) {
		codigo = "GC-" + p.ID.S() // chave estável: reexecutar acha o mesmo item
	}
	pb, pl := p.Fiscal.PesoBruto, p.Fiscal.PesoLiquido
	if pb == "" {
		pb = p.Peso
	}
	in := itens.ItemInput{Nome: p.Nome.S(), Codigo: codigo, CodigoBarras: p.CodigoBarra.S(), Custo: num("custo", p.ValorCusto), Descricao: p.Descricao.S(),
		NCM: br.Digits(p.Fiscal.NCM.S()), CEST: br.Digits(p.Fiscal.CEST.S()), PesoBruto: num("peso_bruto", pb), PesoLiquido: num("peso_liquido", pl),
		Largura: num("largura", p.Largura), Altura: num("altura", p.Altura), Comprimento: num("comprimento", p.Comprimento)}
	for _, campo := range []*string{&in.PesoBruto, &in.PesoLiquido, &in.Largura, &in.Altura, &in.Comprimento} {
		if *campo != "" && decimal.RequireFromString(*campo).IsZero() {
			*campo = ""
		}
	}
	if o := strings.TrimSpace(p.Fiscal.Origem.S()); o != "" {
		if n, ok := itens.OrigemDaPlanilha(o); !ok {
			f.Add("origem", msgOrigem)
		} else {
			in.Origem = &n
		}
	}
	if p.Ativo != "" {
		a := p.Ativo.Bool()
		in.Ativo = &a
	}
	if p.MovimentaEstoque != "" {
		m := p.MovimentaEstoque.Bool()
		in.MovimentaEstoque = &m
	}
	venda := num("valor_venda", p.ValorVenda)
	if p.PossuiVariacao.Bool() && len(p.Variacoes) > 0 {
		if r.jaMapeado {
			// produto com grade já migrado: a grade só muda pelo cadastro (o UpsertTx recusa atualizar item com variações)
			return resultadoGC{acao: "ignorar", id: r.mapeadoID, ref: ref}, nil
		}
		in.PossuiVariacoes = true
		for _, vr := range p.Variacoes {
			x := vr.Variacao
			if x.Nome == "" {
				continue
			}
			va := itens.Variacao{Variacao: x.Nome.S(), Codigo: x.Codigo.S(), CodigoBarras: x.CodigoBarra.S()}
			if len(x.Valores) > 0 {
				if s, ok := numAPI(x.Valores[0].ValorVenda); ok && s != "" && s != venda {
					va.Valor = &s
				}
			}
			in.Variacoes = append(in.Variacoes, va)
		}
	}
	if err := f.Err(); err != nil {
		return resultadoGC{ref: ref}, err
	}
	unidade := p.SiglaUnidade.S()
	if unidade == "" {
		unidade = p.Unidade.S()
	}
	criado, id, err := r.s.it.UpsertTx(ctx, tx, itens.Produto, itens.LinhaMigracao{In: in, Grupo: p.NomeGrupo.S(), Unidade: unidade, ValorVenda: venda}, r.cache)
	if err != nil {
		return resultadoGC{ref: ref}, err
	}
	return resultadoGC{acao: acaoDe(criado), id: id, ref: ref}, nil
}

func procServico(ctx context.Context, tx pgx.Tx, r *rodada, _ unidadeGC, raw json.RawMessage) (resultadoGC, error) {
	var sv gc.Servico
	if err := gc.Decodificar(raw, &sv); err != nil {
		return resultadoGC{}, inesperado()
	}
	codigo := sv.Codigo.S()
	if codigo == "" {
		codigo = "GC-S" + sv.ID.S()
	}
	valor, ok := numAPI(sv.ValorVenda)
	if !ok {
		return resultadoGC{ref: sv.Nome.S()}, campoInvalido("valor_venda", sv.ValorVenda.S(), "um valor")
	}
	criado, id, err := r.s.it.UpsertTx(ctx, tx, itens.Servico, itens.LinhaMigracao{In: itens.ItemInput{Nome: sv.Nome.S(), Codigo: codigo, Descricao: sv.Observacoes.S()}, ValorVenda: valor}, r.cache)
	if err != nil {
		return resultadoGC{ref: sv.Nome.S()}, err
	}
	return resultadoGC{acao: acaoDe(criado), id: id, ref: sv.Nome.S()}, nil
}

// procEstoque lança o saldo de hoje como entrada de migração (movimento.Aplicar; nunca UPDATE direto no saldo).
func procEstoque(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error) {
	var x gc.EstoqueItem
	if err := gc.Decodificar(raw, &x); err != nil {
		return resultadoGC{}, inesperado()
	}
	ref := x.Nome.S()
	if x.Variacao != "" {
		ref += " - " + x.Variacao.S()
	}
	qtdTxt, ok := numAPI(x.Estoque)
	if !ok {
		return resultadoGC{ref: ref}, campoInvalido("quantidade", x.Estoque.S(), "uma quantidade")
	}
	qtd := decimal.Zero
	if qtdTxt != "" {
		qtd = decimal.RequireFromString(qtdTxt)
	}
	if qtd.IsZero() {
		return resultadoGC{acao: "ignorar", ref: ref}, nil
	}
	if qtd.IsNegative() {
		return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"quantidade": "Saldo negativo no GestãoClick não é migrado; ajuste o estoque depois no Nitrous."})
	}
	pai, achou, err := r.idDe(ctx, tx, "produtos", x.ProdutoID.S())
	if err != nil {
		return resultadoGC{ref: ref}, err
	}
	if !achou {
		return resultadoGC{ref: ref}, errDependencia{"Produto ainda não migrado: migre os produtos antes do estoque."}
	}
	item := pai
	if x.Variacao != "" {
		if err := tx.QueryRow(ctx, `SELECT id FROM itens WHERE pai_id = $1 AND lower(variacao) = lower($2) AND deleted_at IS NULL LIMIT 1`, pai, x.Variacao.S()).Scan(&item); err != nil {
			if err == pgx.ErrNoRows {
				return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"variacao": "A variação \"" + x.Variacao.S() + "\" não existe no produto do Nitrous."})
			}
			return resultadoGC{ref: ref}, err
		}
	}
	var jaMigrado bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM estoque_movimentos WHERE item_id = $1 AND loja_id = $2 AND origem = 'migracao')`, item, u.loja).Scan(&jaMigrado); err != nil {
		return resultadoGC{ref: ref}, err
	}
	if jaMigrado {
		return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"quantidade": "Este produto já tem saldo migrado nesta loja (pela planilha ou antes)."})
	}
	custo := decAPI(x.ValorCusto)
	informado := !custo.IsZero() // o custo veio do GestãoClick (o da loja); sem ele a entrada usa o do cadastro e a loja segue nele
	if custo.IsZero() {
		if err := tx.QueryRow(ctx, `SELECT custo FROM itens WHERE id = $1`, item).Scan(&custo); err != nil {
			return resultadoGC{ref: ref}, err
		}
	}
	if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
		return resultadoGC{ref: ref}, err
	}
	exec := r.execID
	if _, err := movimento.Aplicar(ctx, tx, movimento.Mov{LojaID: u.loja, ItemID: item, Tipo: movimento.Entrada, Qtd: qtd, Custo: custo, Origem: "migracao", OrigemID: &exec,
		Desc: "Saldo migrado do GestãoClick (API)"}); err != nil {
		return resultadoGC{ref: ref}, err
	}
	if informado {
		if err := movimento.DefinirCustoInicial(ctx, tx, u.loja, item, custo, movimento.Mudanca{OrigemID: &exec, Desc: "Custo migrado do GestãoClick (API)"}); err != nil {
			return resultadoGC{ref: ref}, err
		}
	}
	return resultadoGC{acao: "criar", id: item, ref: ref}, nil
}

// pessoaDe acha a pessoa do Nitrous pelo id do GestãoClick no mapa (cliente, fornecedor ou transportadora).
// tinha diz se o registro apontava para alguém.
func (r *rodada) pessoaDe(ctx context.Context, tx pgx.Tx, ids ...[2]string) (*uuid.UUID, bool, error) {
	tinha := false
	for _, par := range ids {
		if strings.TrimSpace(par[1]) == "" || par[1] == "0" {
			continue
		}
		tinha = true
		id, ok, err := r.idDe(ctx, tx, par[0], par[1])
		if err != nil {
			return nil, tinha, err
		}
		if ok {
			return &id, tinha, nil
		}
	}
	return nil, tinha, nil
}

// procContaAberta cria a conta em aberto pelo financeiro (CriarEmTx), na loja do mapa, com as regras do lançamento comum.
func procContaAberta(tipo string) procGC {
	return func(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error) {
		var l gc.Lancamento
		if err := gc.Decodificar(raw, &l); err != nil {
			return resultadoGC{}, inesperado()
		}
		ref := strings.TrimSpace(l.Codigo.S() + " " + l.Descricao.S())
		if l.Liquidado.Bool() {
			return resultadoGC{acao: "ignorar", ref: ref}, nil // baixada depois da listagem: não é conta em aberto
		}
		valor := decAPI(l.ValorTotal)
		if valor.IsZero() {
			valor = decAPI(l.Valor)
		}
		if !valor.IsPositive() {
			return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"valor": "Conta sem valor no GestãoClick."})
		}
		venc := dataAPI(l.DataVencimento)
		if venc == "" {
			return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"vencimento": "Conta sem vencimento no GestãoClick."})
		}
		comp := dataAPI(l.DataCompetencia)
		if comp == "" {
			comp = venc
		}
		pessoa, tinha, err := r.pessoaDe(ctx, tx, [2]string{"clientes", l.ClienteID.S()}, [2]string{"fornecedores", l.FornecedorID.S()}, [2]string{"transportadoras", l.TransportadoraID.S()})
		if err != nil {
			return resultadoGC{ref: ref}, err
		}
		if pessoa == nil && tinha {
			return resultadoGC{ref: ref}, errDependencia{"Cliente ou fornecedor da conta ainda não migrado: migre os cadastros antes das contas."}
		}
		ctx = ctxLoja(ctx, u.loja)
		pad, err := r.padraoContas(ctx, tx, tipo, u.loja)
		if err != nil {
			return resultadoGC{ref: ref}, err
		}
		desc := "GC"
		if c := l.Codigo.S(); c != "" {
			desc += " " + c
		}
		if d := l.Descricao.S(); d != "" {
			desc += " " + d
		}
		desc = pt.Limitar(desc, 200)
		obs := "Migrado do GestãoClick (API)"
		if n := l.NomePlanoConta.S(); n != "" {
			obs += ". Plano de contas no GestãoClick: " + n
		}
		pago := false
		lc, err := r.s.fin.CriarEmTx(ctx, tx, tipo, financeiro.LancamentoInput{Descricao: desc, Competencia: comp, Vencimento: venc, Valor: valor.StringFixed(2), PessoaID: pessoa,
			PlanoContaID: &pad.plano, FormaPagamentoID: pad.forma, ContaBancariaID: pad.conta, Observacao: obs, Pago: &pago})
		if err != nil {
			return resultadoGC{ref: ref}, err
		}
		return resultadoGC{acao: "criar", id: lc.ID, ref: ref}, nil
	}
}

type padraoConta struct{ conta, forma, plano uuid.UUID }

// padraoContas reaproveita os padrões da migração por planilha (prepararContas): conta da loja, forma e plano de contas.
func (r *rodada) padraoContas(ctx context.Context, tx pgx.Tx, tipo string, loja uuid.UUID) (padraoConta, error) {
	k := tipo + ":" + loja.String()
	if p, ok := r.contas[k]; ok {
		return p, nil
	}
	e := &execucao{s: r.s, l: lote{LoteMigracao: LoteMigracao{Tipo: Contas, Parametros: ParametrosMigracao{TipoConta: tipo, ContaBancariaID: r.opcoes.ContaBancariaID, FormaPagamentoID: r.opcoes.FormaPagamentoID}}}}
	if _, err := e.prepararContas(ctx, tx); err != nil {
		return padraoConta{}, err
	}
	p := padraoConta{conta: e.conta, forma: e.forma, plano: e.plano}
	r.contas[k] = p
	return p, nil
}

// procHistorico guarda o documento só para consulta, ligado à loja e (se já migrada) à pessoa.
func procHistorico(tipo string) procGC {
	return func(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error) {
		h, pessoas, err := historicoDe(tipo, raw)
		if err != nil {
			return resultadoGC{}, err
		}
		if h.externo == "" {
			return resultadoGC{}, apperr.InvalidMsg("Registro sem id no GestãoClick.")
		}
		pessoa, _, err := r.pessoaDe(ctx, tx, pessoas...)
		if err != nil {
			return resultadoGC{ref: h.numero}, err
		}
		var loja *uuid.UUID
		if u.loja != uuid.Nil {
			loja = &u.loja
		}
		var data *string
		if h.data != "" {
			data = &h.data
		}
		id := uuid.Must(uuid.NewV7())
		exec := r.execID
		tag, err := tx.Exec(ctx, `INSERT INTO migracao_gc_historico (id, tenant_id, tipo, externo_id, loja_id, pessoa_id, pessoa_nome, numero, data, valor_total, situacao, chave, descricao, dados, execucao_id)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8::date, $9::numeric, $10, $11, $12, $13, $14) ON CONFLICT (tenant_id, tipo, externo_id) DO NOTHING`,
			id, tipo, h.externo, loja, pessoa, pt.Limitar(h.pessoa, 200), pt.Limitar(h.numero, 60), data, h.valor.StringFixed(2), pt.Limitar(h.situacao, 80), h.chave, pt.Limitar(h.descricao, 300), []byte(raw), exec)
		if err != nil {
			return resultadoGC{ref: h.numero}, err
		}
		if tag.RowsAffected() == 0 {
			if err := tx.QueryRow(ctx, `SELECT id FROM migracao_gc_historico WHERE tipo = $1 AND externo_id = $2`, tipo, h.externo).Scan(&id); err != nil {
				return resultadoGC{ref: h.numero}, err
			}
			return resultadoGC{acao: "ignorar", id: id, ref: h.numero}, nil
		}
		return resultadoGC{acao: "criar", id: id, ref: h.numero}, nil
	}
}

type historicoGC struct {
	externo, numero, data, pessoa, situacao, chave, descricao string
	valor                                                     decimal.Decimal
}

func chave44(s string) string {
	if d := br.Digits(s); len(d) == 44 {
		return d
	}
	return ""
}

// historicoDe tira o resumo de cada tipo de documento (o registro inteiro vai em «dados»).
func historicoDe(tipo string, raw json.RawMessage) (historicoGC, [][2]string, error) {
	switch tipo {
	case "venda", "orcamento":
		var p gc.Pedido
		if gc.Decodificar(raw, &p) != nil {
			return historicoGC{}, nil, inesperado()
		}
		desc := ""
		if p.NomeVendedor != "" {
			desc = "Vendedor: " + p.NomeVendedor.S()
		}
		return historicoGC{externo: p.ID.S(), numero: p.Codigo.S(), data: dataAPI(p.Data), pessoa: p.NomeCliente.S(), situacao: p.NomeSituacao.S(), descricao: desc, valor: decAPI(p.ValorTotal)},
			[][2]string{{"clientes", p.ClienteID.S()}}, nil
	case "compra":
		var c gc.Compra
		if gc.Decodificar(raw, &c) != nil {
			return historicoGC{}, nil, inesperado()
		}
		desc := ""
		if c.NumeroNFE != "" {
			desc = "NF-e " + c.NumeroNFE.S()
		}
		return historicoGC{externo: c.ID.S(), numero: c.Codigo.S(), data: dataAPI(c.DataEmissao), pessoa: c.NomeFornecedor.S(), situacao: c.NomeSituacao.S(), descricao: desc, valor: decAPI(c.ValorTotal)},
			[][2]string{{"fornecedores", c.FornecedorID.S()}}, nil
	case "nfe", "nfce":
		var n gc.NotaFiscal
		if gc.Decodificar(raw, &n) != nil {
			return historicoGC{}, nil, inesperado()
		}
		num := n.NumeroNF.S()
		if n.Serie != "" {
			num += " série " + n.Serie.S()
		}
		return historicoGC{externo: n.ID.S(), numero: num, data: dataAPI(n.DataEmissao), pessoa: n.DestinatarioNome.S(), situacao: n.SituacaoNF.S(), chave: chave44(n.Chave.S()),
			descricao: n.NaturezaOperacao.S(), valor: decAPI(n.ValorTotalNF)}, [][2]string{{"clientes", n.DestinatarioID.S()}}, nil
	case "nfse":
		var n gc.NotaServico
		if gc.Decodificar(raw, &n) != nil {
			return historicoGC{}, nil, inesperado()
		}
		rps := n.RPS.S()
		if rps == "" {
			rps = n.Codigo.S()
		}
		num := n.Numero.S()
		if rps != "" {
			num = strings.TrimSpace(num + " RPS " + rps)
		}
		return historicoGC{externo: n.ID.S(), numero: num, data: dataAPI(n.DataEmissao), pessoa: n.DestinatarioNomeCliente.S(), situacao: n.Situacao.S(), valor: decAPI(n.ValorTotal)},
			[][2]string{{"clientes", n.DestinatarioIDCliente.S()}}, nil
	case "nfe_entrada":
		var n gc.NotaEntrada
		if gc.Decodificar(raw, &n) != nil {
			return historicoGC{}, nil, inesperado()
		}
		desc := strings.ToUpper(n.Tipo.S())
		if n.XMLDisponivel.Bool() {
			desc = strings.TrimSpace(desc + " (XML disponível no GestãoClick)")
		}
		return historicoGC{externo: n.ID.S(), numero: n.NumeroNFSe.S(), data: dataAPI(n.DataEmissao), pessoa: n.Fornecedor.S(), situacao: n.NomeSituacao.S(), chave: chave44(n.Chave.S()),
			descricao: desc, valor: decAPI(n.ValorTotal)}, nil, nil
	case "recebimento", "pagamento":
		var l gc.Lancamento
		if gc.Decodificar(raw, &l) != nil {
			return historicoGC{}, nil, inesperado()
		}
		pessoa := l.NomeCliente.S()
		for _, n := range []gc.Txt{l.NomeFornecedor, l.NomeTransportadora, l.NomeFuncionario} {
			if pessoa == "" {
				pessoa = n.S()
			}
		}
		data := dataAPI(l.DataLiquidacao)
		if data == "" {
			data = dataAPI(l.DataVencimento)
		}
		valor := decAPI(l.ValorTotal)
		if valor.IsZero() {
			valor = decAPI(l.Valor)
		}
		desc := l.Descricao.S()
		if n := l.NomePlanoConta.S(); n != "" {
			desc = strings.TrimSpace(desc + " · " + n)
		}
		return historicoGC{externo: l.ID.S(), numero: l.Codigo.S(), data: data, pessoa: pessoa, situacao: "Quitado", descricao: desc, valor: valor},
			[][2]string{{"clientes", l.ClienteID.S()}, {"fornecedores", l.FornecedorID.S()}, {"transportadoras", l.TransportadoraID.S()}}, nil
	}
	return historicoGC{}, nil, errors.New("tipo de histórico desconhecido")
}
