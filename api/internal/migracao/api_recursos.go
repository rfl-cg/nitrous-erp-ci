package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/itens"
	gc "nitrous/api/internal/migracao/gestaoclick"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	pt "nitrous/api/internal/platform/texto"
)

// Cada recurso do GestãoClick: de onde vem (rota da API oficial), se é por loja, e como vira registro do Nitrous.
// Cadastros passam pelos mesmos services da migração por planilha (UpsertTx), o estoque pelo movimento com origem
// «migracao», as contas em aberto pelo financeiro (CriarEmTx). O histórico só é guardado para consulta: não move estoque,
// não lança financeiro e não emite nota (migracao_gc_historico).

// RecursoGC descreve um recurso para a tela e para os agentes.
type RecursoGC struct {
	Chave   string `json:"chave"`
	Titulo  string `json:"titulo"`
	Grupo   string `json:"grupo" enum:"cadastros,estoque,contas,historico"`
	PorLoja bool   `json:"por_loja" doc:"Lido por loja (apenas as lojas vinculadas no mapa)"`
	// PrecisaDeLoja também vale para produtos e fotos, lidos loja a loja quando há mapa
	PrecisaDeLoja bool     `json:"precisa_de_loja" doc:"Só é executado com as lojas do GestãoClick vinculadas a lojas do Nitrous"`
	Depende       []string `json:"depende" doc:"Recursos que precisam ter rodado antes (na mesma execução ou numa anterior)"`
	Descricao     string   `json:"descricao"`
}

type unidadeGC struct {
	lojaGC string
	loja   uuid.UUID
	q      url.Values
}

type resultadoGC struct {
	acao   string // criar, atualizar, ignorar, historico (só consulta)
	id     uuid.UUID
	ref    string
	avisos []string // o que entrou diferente da origem: vai para o relatório sem desfazer o registro
	// semMarca: o registro apontado não foi escrito (está editado no Nitrous), então a marca dele não muda
	semMarca bool
}

// precisaDeLoja: sem o mapa de lojas, os tokens só alcançam a loja padrão do GestãoClick.
func (d defRecurso) precisaDeLoja() bool { return d.PorLoja || d.lojaALoja }

// errDependencia: o registro aponta para outro que ainda não foi migrado (a prévia conta à parte).
type errDependencia struct{ msg string }

func (e errDependencia) Error() string { return e.msg }

type procGC func(ctx context.Context, tx pgx.Tx, r *rodada, u unidadeGC, raw json.RawMessage) (resultadoGC, error)

type defRecurso struct {
	RecursoGC
	caminho string
	// unico: depois de migrado, nunca mais é tocado (estoque, contas, histórico). Sem ele, o registro que mudou no
	// GestãoClick atualiza o do Nitrous; o que não mudou é ignorado.
	unico bool
	// lojaALoja: com lojas ligadas no mapa, é lido uma vez por loja (sem mapa, uma leitura só); o mesmo id nas duas lojas é um
	// registro só, e o hash de cada loja é guardado à parte.
	lojaALoja bool
	// semTx: cada registro grava na própria transação (arquivos grandes fora da transação da página).
	semTx  bool
	perms  []string
	query  []url.Values // uma unidade por variação de consulta (ex.: vendas e vendas de balcão)
	datas  string       // "periodo": data_inicio/data_fim do histórico; "aberto" e "quitado": financeiro, sempre com período (fim distante); "janelas": 12 meses por vez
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
	{RecursoGC: RecursoGC{Chave: "funcionarios", Titulo: "Funcionários e vendedores", Grupo: "cadastros", Descricao: "Somente o cadastro, sem acesso ao sistema, nas lojas vinculadas. Importados antes dos clientes, que indicam o vendedor."},
		caminho: "funcionarios", perms: []string{"cadastros.funcionarios.criar"}, proc: procFuncionario},
	{RecursoGC: RecursoGC{Chave: "clientes", Titulo: "Clientes", Grupo: "cadastros", Descricao: "CPF/CNPJ, inscrições, contatos, endereço, limite de crédito, vendedor, contribuinte, aniversário e situação (ativo ou inativo)."},
		caminho: "clientes", perms: []string{"cadastros.clientes.criar", "cadastros.clientes.editar"}, proc: procPessoa(cadastros.Cliente)},
	{RecursoGC: RecursoGC{Chave: "fornecedores", Titulo: "Fornecedores", Grupo: "cadastros", Descricao: "CPF/CNPJ, inscrições, contatos e endereço."},
		caminho: "fornecedores", perms: []string{"cadastros.fornecedores.criar", "cadastros.fornecedores.editar"}, proc: procPessoa(cadastros.Fornecedor)},
	{RecursoGC: RecursoGC{Chave: "transportadoras", Titulo: "Transportadoras", Grupo: "cadastros", Descricao: "CPF/CNPJ, inscrições, contatos e endereço."},
		caminho: "transportadoras", perms: []string{"cadastros.transportadoras.criar", "cadastros.transportadoras.editar"}, proc: procPessoa(cadastros.Transportadora)},
	{RecursoGC: RecursoGC{Chave: "produtos", Titulo: "Produtos", Grupo: "cadastros", Depende: []string{"categorias"}, Descricao: "Produtos das duas lojas, sem duplicar: código, código de barras, unidade, variações, NCM, CEST, custo, preço e as tabelas de preço de cada loja."},
		caminho: "produtos", lojaALoja: true, perms: []string{"itens.produtos.criar", "itens.produtos.editar"}, proc: procProduto},
	{RecursoGC: RecursoGC{Chave: "servicos", Titulo: "Serviços", Grupo: "cadastros", Descricao: "Código, nome e valor."},
		caminho: "servicos", perms: []string{"itens.servicos.criar", "itens.servicos.editar"}, proc: procServico},
	{RecursoGC: RecursoGC{Chave: "estoque", Titulo: "Estoque por loja", Grupo: "estoque", PorLoja: true, Depende: []string{"produtos"}, Descricao: "Saldo atual de cada produto e variação (entrada de migração) e o estoque mínimo e máximo. Saldos negativos não são lançados e constam no relatório."},
		caminho: "relatorios/estoque", unico: true, perms: []string{"estoque.ajustes.criar"}, proc: procEstoque, extern: externoEstoque},
	{RecursoGC: RecursoGC{Chave: "contas_receber", Titulo: "Contas a receber em aberto", Grupo: "contas", PorLoja: true, Depende: []string{"clientes"}, Descricao: "As vencidas a partir da data de corte e as que vão vencer são lançadas como contas a receber em aberto; as anteriores ficam somente no histórico. Nenhuma cobrança ou aviso é enviado."},
		caminho: "recebimentos", unico: true, perms: []string{"financeiro.receber.criar"}, query: []url.Values{v("liquidado", "ab")}, datas: "aberto", proc: procContaAberta("receber")},
	{RecursoGC: RecursoGC{Chave: "contas_pagar", Titulo: "Contas a pagar em aberto", Grupo: "contas", PorLoja: true, Depende: []string{"fornecedores"}, Descricao: "As vencidas a partir da data de corte e as que vão vencer são lançadas como contas a pagar em aberto; as anteriores ficam somente no histórico."},
		caminho: "pagamentos", unico: true, perms: []string{"financeiro.pagar.criar"}, query: []url.Values{v("liquidado", "ab")}, datas: "aberto", proc: procContaAberta("pagar")},
	{RecursoGC: RecursoGC{Chave: "vendas", Titulo: "Histórico de vendas", Grupo: "historico", PorLoja: true, Descricao: "Vendas de produto, de serviço e de balcão, somente para consulta (sem movimentar o estoque nem o financeiro)."},
		caminho: "vendas", unico: true, query: []url.Values{v(), v("tipo", "vendas_balcao")}, datas: "periodo", proc: procHistorico("venda")},
	{RecursoGC: RecursoGC{Chave: "orcamentos", Titulo: "Histórico de orçamentos", Grupo: "historico", PorLoja: true, Descricao: "Somente para consulta."},
		caminho: "orcamentos", unico: true, datas: "periodo", proc: procHistorico("orcamento")},
	{RecursoGC: RecursoGC{Chave: "compras", Titulo: "Histórico de compras", Grupo: "historico", PorLoja: true, Descricao: "Compras de produtos e de serviços, somente para consulta (sem entrada de estoque nem contas)."},
		caminho: "compras", unico: true, query: []url.Values{v("tipo", "P"), v("tipo", "S")}, datas: "periodo", proc: procHistorico("compra")},
	{RecursoGC: RecursoGC{Chave: "nfe", Titulo: "NF-e emitidas", Grupo: "historico", PorLoja: true, Descricao: "Número, chave, destinatário, valor e situação. A API não fornece o XML: importe os XMLs no módulo Fiscal; o vínculo é feito pela chave de acesso."},
		caminho: "notas_fiscais_produtos", unico: true, datas: "periodo", proc: procHistorico("nfe")},
	{RecursoGC: RecursoGC{Chave: "nfce", Titulo: "NFC-e emitidas", Grupo: "historico", PorLoja: true, Descricao: "Número, chave, consumidor, valor e situação (o XML vem pela importação do Fiscal)."},
		caminho: "notas_fiscais_consumidores", unico: true, datas: "periodo", proc: procHistorico("nfce")},
	{RecursoGC: RecursoGC{Chave: "nfse", Titulo: "NFS-e emitidas", Grupo: "historico", PorLoja: true, Descricao: "Número, RPS, tomador, valor e situação."},
		caminho: "notas_fiscais_servicos", unico: true, datas: "periodo", proc: procHistorico("nfse")},
	{RecursoGC: RecursoGC{Chave: "notas_entrada", Titulo: "Notas recebidas (entrada)", Grupo: "historico", PorLoja: true, Descricao: "As notas de compra recebidas no GestãoClick, somente para consulta (o XML vem pela importação do Fiscal)."},
		caminho: "notas_fiscais_compras", unico: true, datas: "janelas", proc: procHistorico("nfe_entrada")},
	{RecursoGC: RecursoGC{Chave: "recebimentos_quitados", Titulo: "Recebimentos quitados", Grupo: "historico", PorLoja: true, Descricao: "O financeiro já recebido, somente para consulta (não entra no saldo das contas nem na DRE)."},
		caminho: "recebimentos", unico: true, query: []url.Values{v("liquidado", "pg")}, datas: "quitado", proc: procHistorico("recebimento")},
	{RecursoGC: RecursoGC{Chave: "pagamentos_quitados", Titulo: "Pagamentos quitados", Grupo: "historico", PorLoja: true, Descricao: "O financeiro já pago, somente para consulta (não entra no saldo das contas nem na DRE)."},
		caminho: "pagamentos", unico: true, query: []url.Values{v("liquidado", "pg")}, datas: "quitado", proc: procHistorico("pagamento")},
	{RecursoGC: RecursoGC{Chave: recursoFotos, Titulo: "Fotos dos produtos", Grupo: "cadastros", Depende: []string{"produtos"}, Descricao: "Importa as fotos dos produtos (PNG ou JPG, até 5 MB). Opcional e pode ser retomada; fotos com falha constam no relatório e não interrompem a importação."},
		caminho: "produtos", lojaALoja: true, unico: true, semTx: true, perms: []string{"itens.produtos.editar"}},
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
		r.PrecisaDeLoja = d.precisaDeLoja()
		if r.Depende == nil {
			r.Depende = []string{}
		}
		out = append(out, r)
	}
	return out
}

// inicioDoFinanceiro e fimDoFinanceiro são o «todo o período» das listas do financeiro.
const inicioDoFinanceiro, fimDoFinanceiro = "2000-01-01", "2099-12-31"

// unidades é a lista de consultas de um recurso: uma por loja do mapa (se for por loja), por variação e por janela de datas.
func (d defRecurso) unidades(o OpcoesGC, mapa map[string]uuid.UUID, hoje time.Time) []unidadeGC {
	lojas := []string{""}
	if d.PorLoja || (d.lojaALoja && len(mapa) > 0) {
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
	case "aberto", "quitado":
		// /recebimentos e /pagamentos, sem data_inicio e data_fim, respondem só o mês atual (conferido na API real). O fim é
		// distante porque a conta pode ter vencimento futuro mesmo já paga.
		desde := inicioDoFinanceiro
		if d.datas == "quitado" && o.HistoricoDesde != "" {
			desde = o.HistoricoDesde
		}
		janelas = [][2]string{{desde, fimDoFinanceiro}}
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
	recurso := map[cadastros.Papel]string{cadastros.Cliente: "clientes", cadastros.Fornecedor: "fornecedores", cadastros.Transportadora: "transportadoras"}[papel]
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
		avisos := cadastros.AjustarParaMigracao(&in, p.ID.S())
		if papel == cadastros.Cliente {
			a, err := r.dadosDeCliente(ctx, tx, p, &in)
			if err != nil {
				return resultadoGC{ref: in.Nome}, err
			}
			avisos = append(avisos, a...)
		}
		res, err := r.gravarPessoa(ctx, tx, papel, recurso, p.ID.S(), in)
		res.avisos = append(avisos, res.avisos...)
		return res, err
	}
}

// gravarPessoa cria ou atualiza a pessoa. Quem já veio antes é atualizado pelo mapa de ids; outro registro do GestãoClick com o
// mesmo CPF/CNPJ vira a mesma pessoa, pelas regras de cadastros.FundirTx, e o relatório diz qual com qual.
func (r *rodada) gravarPessoa(ctx context.Context, tx pgx.Tx, papel cadastros.Papel, recurso, externo string, in cadastros.PessoaInput) (resultadoGC, error) {
	res := resultadoGC{ref: in.Nome}
	alvo := uuid.Nil
	if r.jaMapeado {
		var vivo bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pessoas WHERE id = $1 AND deleted_at IS NULL)`, r.mapeadoID).Scan(&vivo); err != nil {
			return res, err
		}
		if vivo {
			alvo = r.mapeadoID
		} else if fica, err := r.preservar(ctx, tx, r.mapeadoID); err != nil || fica {
			res.acao, res.avisos = "ignorar", []string{msgEditado}
			return res, err
		}
	}
	if alvo == uuid.Nil && in.Documento != "" {
		id, achou, err := cadastros.PessoaPorChave(ctx, tx, papel, in.Documento, "")
		if err != nil {
			return res, err
		}
		if achou {
			alvo = id
		}
	}
	var outro string
	if alvo != uuid.Nil {
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT externo_id FROM migracao_gc_ids WHERE recurso = $1 AND nitrous_id = $2 AND externo_id <> $3 ORDER BY externo_id LIMIT 1), '')`,
			recurso, alvo, externo).Scan(&outro); err != nil {
			return res, err
		}
		fica, err := r.preservar(ctx, tx, alvo)
		if err != nil {
			return res, err
		}
		if fica {
			res.acao, res.avisos = "ignorar", []string{msgEditado}
			// o segundo cadastro com o mesmo documento ainda precisa do mapa: as contas dele apontam para esta pessoa
			if !r.jaMapeado && outro != "" {
				res.id, res.semMarca = alvo, true
			}
			return res, nil
		}
	}
	switch {
	case outro != "":
		f, err := r.s.cad.FundirTx(ctx, tx, papel, alvo, in)
		if err != nil {
			return res, err
		}
		res.id, res.acao, res.ref = alvo, "atualizar", f.OutroNome+" + "+in.Nome
		if f.AtivoAntes && in.Ativo != nil && !*in.Ativo {
			res.acao = "ignorar"
		}
		res.avisos = []string{textoFusao(papel, outro, externo, f, in)}
	case r.jaMapeado && alvo != uuid.Nil:
		if err := r.s.cad.AtualizarMigracaoTx(ctx, tx, papel, alvo, in); err != nil {
			return res, err
		}
		res.id, res.acao = alvo, "atualizar"
	default:
		u, err := r.s.cad.UpsertTx(ctx, tx, papel, in, r.novos)
		if err != nil {
			return res, err
		}
		res.id, res.acao = u.ID, acaoDe(u.Criada)
	}
	return res, nil
}

// textoFusao descreve a junção sem nomes (eles vão na identificação da linha, que as telas de agentes mascaram).
func textoFusao(papel cadastros.Papel, outro, este string, f cadastros.Fusao, in cadastros.PessoaInput) string {
	ativo := func(a bool) string {
		if a {
			return "ativo"
		}
		return "inativo"
	}
	ativoEste := in.Ativo == nil || *in.Ativo
	s := fmt.Sprintf("Os cadastros %s e %s do GestãoClick têm o mesmo CPF/CNPJ e foram unificados (o %s estava %s, o %s está %s)", outro, este, outro, ativo(f.AtivoAntes), este, ativo(ativoEste))
	if papel == cadastros.Cliente {
		limite := func(v *string) string {
			if v == nil {
				return "sem limite"
			}
			return *v
		}
		s += fmt.Sprintf(". Limite de crédito: %s no primeiro, %s no segundo, ficou %s", limite(f.LimiteAntes), limite(in.LimiteCredito), limite(f.LimiteFim))
	}
	return s + "; ficou " + ativo(f.AtivoFim) + "."
}

// reValorLimite: o que o limite de crédito aceita.
var reValorLimite = regexp.MustCompile(`^\d{1,12}(\.\d{1,2})?$`)

// dadosDeCliente traz o que só o cliente tem: limite de crédito, se pode ultrapassar, tipo de contribuinte e o vendedor (pelo
// funcionário migrado; sem ele, o cliente entra sem vendedor).
func (r *rodada) dadosDeCliente(ctx context.Context, tx pgx.Tx, p gc.Pessoa, in *cadastros.PessoaInput) ([]string, error) {
	var avisos []string
	if p.LimiteCredito != "" {
		v := decAPI(p.LimiteCredito).Round(2)
		_, ok := numAPI(p.LimiteCredito)
		switch n := v.String(); {
		case !ok || v.IsNegative() || v.IsPositive() && !reValorLimite.MatchString(n):
			avisos = append(avisos, "Limite de crédito ilegível no GestãoClick: o cliente foi importado sem limite; confira.")
		case v.IsPositive():
			in.LimiteCredito = &n
		}
	}
	in.PermiteExcederLimite = p.PermiteExceder.Bool()
	switch p.TipoContribuinte {
	case "1", "2", "9":
		t := int(p.TipoContribuinte[0] - '0')
		in.TipoContribuinte = &t
	}
	vendedor, _, err := r.pessoaDe(ctx, tx, [2]string{"funcionarios", p.VendedorID.S()})
	in.VendedorID = vendedor
	return avisos, err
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
	// os mesmos ajustes das outras pessoas: a ficha nunca fica de fora por causa de um campo
	in := cadastros.PessoaInput{TipoPessoa: "PF", Nome: f.Nome.S(), Documento: f.CPF.S(), Email: f.Email.S(), Telefone: f.Telefone.S(), Celular: cel}
	avisos := cadastros.AjustarParaMigracao(&in, f.ID.S())
	id, criado, err := r.s.cad.FuncionarioMigracaoTx(ctx, tx, cadastros.FuncionarioMigracao{Nome: in.Nome, CPF: in.Documento, Email: in.Email, Telefone: in.Telefone,
		Celular: in.Celular, Observacoes: in.Observacoes, Ativo: f.Ativo == "" || f.Ativo.Bool(), Lojas: r.lojas})
	if err != nil {
		return resultadoGC{ref: in.Nome}, err
	}
	if !criado {
		return resultadoGC{acao: "ignorar", id: id, ref: in.Nome}, nil // a ficha que já existe fica como está
	}
	return resultadoGC{acao: "criar", id: id, ref: in.Nome, avisos: avisos}, nil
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
	var avisos []string
	valor := numeroDe("O valor", sv.ValorVenda, &avisos)
	in := itens.ItemInput{Nome: sv.Nome.S(), Codigo: codigo, Descricao: sv.Observacoes.S()}
	avisos = append(avisos, itens.AjustarParaMigracao(&in, sv.ID.S())...)
	if r.jaMapeado {
		if fica, err := r.preservar(ctx, tx, r.mapeadoID); err != nil || fica {
			return resultadoGC{acao: "ignorar", ref: in.Nome, avisos: []string{msgEditado}}, err
		}
	}
	criado, id, err := r.s.it.UpsertTx(ctx, tx, itens.Servico, itens.LinhaMigracao{In: in, ValorVenda: valor}, r.cache)
	if err != nil {
		return resultadoGC{ref: in.Nome}, err
	}
	return resultadoGC{acao: acaoDe(criado), id: id, ref: in.Nome, avisos: avisos}, nil
}

// maiorNumero é o maior valor que todas as colunas de preço, custo, peso, medida e quantidade comportam.
var maiorNumero = decimal.NewFromInt(999_999_999)

// numeroDe lê um número que não pode ser negativo; o que não serve fica em branco, com aviso, sem derrubar o registro.
func numeroDe(rotulo string, t gc.Txt, avisos *[]string) string {
	n, ok := numAPI(t)
	if !ok || n != "" && (decimal.RequireFromString(n).IsNegative() || decimal.RequireFromString(n).GreaterThan(maiorNumero)) {
		*avisos = append(*avisos, fmt.Sprintf("%s «%s» é inválido: o campo ficou em branco; confira.", rotulo, pt.Limitar(t.S(), 40)))
		return ""
	}
	return n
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
	minimo, maximo := decAPI(x.EstoqueMinimo), decAPI(x.EstoqueMaximo)
	var avisos []string
	if qtd.Abs().GreaterThan(maiorNumero) {
		return resultadoGC{ref: ref}, apperr.InvalidMsg("Quantidade em estoque grande demais: o saldo não foi lançado; confira no GestãoClick.")
	}
	if minimo.GreaterThan(maiorNumero) || maximo.GreaterThan(maiorNumero) {
		minimo, maximo = decimal.Zero, decimal.Zero
		avisos = append(avisos, "Estoque mínimo ou máximo grande demais: ficou em branco; confira.")
	}
	limites := minimo.IsPositive() || maximo.IsPositive()
	if qtd.IsZero() && !limites {
		return resultadoGC{acao: "ignorar", ref: ref}, nil
	}
	// saldo negativo não vira entrada: vai para o relatório, para alguém contar o produto
	if qtd.IsNegative() {
		avisos = append(avisos, "Saldo negativo ("+qtd.String()+") no GestãoClick não foi lançado: faça a contagem do produto e ajuste o estoque no Nitrous.")
		if !limites {
			return resultadoGC{acao: "ignorar", ref: ref, avisos: avisos}, nil
		}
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
		if err := tx.QueryRow(ctx, `SELECT id FROM itens WHERE pai_id = $1 AND lower(variacao) = lower($2) AND deleted_at IS NULL LIMIT 1`, pai, itens.RotuloMigracao(x.Variacao.S())).Scan(&item); err != nil {
			if err == pgx.ErrNoRows {
				return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"variacao": "A variação \"" + x.Variacao.S() + "\" não existe no produto do Nitrous."})
			}
			return resultadoGC{ref: ref}, err
		}
	}
	produtoEditado, err := r.editado(ctx, tx, pai)
	if err != nil {
		return resultadoGC{ref: ref}, err
	}
	if err := itens.LimitesMigracaoTx(ctx, tx, item, u.loja, minimo, maximo); err != nil {
		return resultadoGC{ref: ref}, err
	}
	if !qtd.IsPositive() {
		return resultadoGC{acao: "ignorar", ref: ref, avisos: avisos}, nil
	}
	var jaMigrado bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM estoque_movimentos WHERE item_id = $1 AND loja_id = $2 AND origem = 'migracao')`, item, u.loja).Scan(&jaMigrado); err != nil {
		return resultadoGC{ref: ref}, err
	}
	if jaMigrado {
		return resultadoGC{ref: ref}, apperr.Invalid(map[string]string{"quantidade": "Este produto já tem saldo migrado nesta loja (pela planilha ou antes)."})
	}
	// o saldo nunca é lançado por cima do que o Nitrous já movimentou (venda, ajuste, compra)
	var movimentado bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM estoque_movimentos WHERE item_id = $1 AND loja_id = $2 AND origem <> 'migracao')`, item, u.loja).Scan(&movimentado); err != nil {
		return resultadoGC{ref: ref}, err
	}
	if movimentado {
		return resultadoGC{acao: "ignorar", ref: ref, avisos: append(avisos, "Este produto já teve movimento no Nitrous nesta loja: o saldo do GestãoClick não foi lançado; faça a contagem do produto.")}, nil
	}
	custo := decAPI(x.ValorCusto)
	if custo.Abs().GreaterThan(maiorNumero) {
		custo = decimal.Zero
		avisos = append(avisos, "Custo grande demais no estoque: prevaleceu o custo do cadastro; confira.")
	}
	informado := !custo.IsZero() // o custo veio do GestãoClick (o da loja); sem ele a entrada usa o do cadastro e a loja segue nele
	if custo.IsZero() {
		if err := tx.QueryRow(ctx, `SELECT custo FROM itens WHERE id = $1`, item).Scan(&custo); err != nil {
			return resultadoGC{ref: ref}, err
		}
	}
	if err := fechamento.ConferirDia(ctx, tx, fechamento.Estoque, br.Hoje()); err != nil {
		return resultadoGC{ref: ref}, err
	}
	if err := entradaSaldoMigrado(ctx, tx, u.loja, item, qtd, custo, informado, r.execID, "Saldo migrado do GestãoClick (API)", "Custo migrado do GestãoClick (API)"); err != nil {
		return resultadoGC{ref: ref}, err
	}
	// a própria entrada mexe no produto (custo): sem edição de antes, o estado novo passa a ser o da migração
	if !produtoEditado {
		if err := r.marcar(ctx, tx, pai); err != nil {
			return resultadoGC{ref: ref}, err
		}
	}
	return resultadoGC{acao: "criar", id: item, ref: ref, avisos: avisos}, nil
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

type padraoConta struct{ conta, forma, plano uuid.UUID }

// padraoContas reaproveita os padrões da migração por planilha (prepararContas): conta da loja, forma e plano de contas.
// A conta é a da loja ativa do contexto, que precisa ser a mesma de «loja» (ctxLoja).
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
		return r.gravarHistorico(ctx, tx, u, tipo, h, pessoas, raw)
	}
}

// gravarHistorico guarda um documento só para consulta, ligado à loja e (se já migrada) à pessoa. Repetir não duplica.
func (r *rodada) gravarHistorico(ctx context.Context, tx pgx.Tx, u unidadeGC, tipo string, h historicoGC, pessoas [][2]string, raw json.RawMessage) (resultadoGC, error) {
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
	tag, err := tx.Exec(ctx, `INSERT INTO migracao_gc_historico (id, tenant_id, tipo, externo_id, loja_id, pessoa_id, pessoa_nome, numero, data, valor_total, situacao, chave, descricao, dados, execucao_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8::date, $9::numeric, $10, $11, $12, $13, $14) ON CONFLICT (tenant_id, tipo, externo_id) DO NOTHING`,
		id, tipo, h.externo, loja, pessoa, pt.Limitar(h.pessoa, 200), pt.Limitar(h.numero, 60), data, h.valor.StringFixed(2), pt.Limitar(h.situacao, 80), h.chave, pt.Limitar(h.descricao, 300), []byte(raw), num.UUIDOuNil(r.execID))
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
