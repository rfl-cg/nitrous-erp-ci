package assistente

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// IA-01: o modelo só PROPÕE. A proposta vira uma linha de ia_acoes e um cartão; só o clique de uma pessoa (Confirmar) executa, pelo
// mesmo service da tela, com as permissões de quem confirmou conferidas de novo. Nenhum caminho de agente (chave de API, OAuth, MCP)
// confirma: a rota exige uma pessoa logada.

const (
	validadeProposta   = 10 * time.Minute
	maxPropostasPorMsg = 3
	maxArgumentosBytes = 32 << 10
	maxLinhasCartao    = 40

	EstadoProposta   = "proposta"
	estadoExecutando = "executando"
	EstadoConfirmada = "confirmada"
	EstadoCancelada  = "cancelada"
	EstadoExpirada   = "expirada"
	EstadoFalhou     = "falhou"

	PermAgir = "ia.agir"
)

// permitida é uma linha da lista curta do v1 (decisão do Rafael, 30/11/2026). Ampliar a lista é acrescentar uma linha aqui, com teste.
// Fora do v1: baixas, estornos, devoluções, transferência de estoque, tudo que é fiscal, pacote do contador, webhooks e configurações.
type permitida struct {
	Nome     string
	Modulo   acesso.ModuloIA // módulo de IA da proposta (PERM-35, §23.8): vira «ia.propor:<modulo>.<nome>» no catálogo comum
	Titulo   func(args map[string]any) string
	Classe   string
	Risco    string
	Perms    string                                // alternativas «a|b»: quem tem uma delas vê a ferramenta
	SemValor bool                                  // a proposta não carrega valor em dinheiro: o teto de proposta do perfil de IA não se aplica
	Exata    func(args map[string]any) string      // a permissão exata da chamada (quando depende dos argumentos)
	Veta     func(args map[string]any) string      // motivo para recusar a proposta (algo que o v1 não faz)
	Link     func(args, res map[string]any) string // tela do registro criado
}

// init declara cada proposta no catálogo comum da IA (platform/acesso/ia_catalogo.go): a ação é a permissão da própria linha (Perms).
// Proposta nova entra com uma linha em permitidas (ou locais) e traz o Modulo; TestIAFerramentasDeclaradas reprova a que ficar sem.
func init() {
	for _, p := range append(append([]permitida(nil), permitidas...), locais...) {
		acesso.RegistrarIA(acesso.EntradaIA{Tipo: acesso.IATipoProposta, Nome: p.Nome, Modulo: p.Modulo, Acao: p.Perms})
	}
}

func fixo(s string) func(map[string]any) string { return func(map[string]any) string { return s } }

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func sub(m map[string]any, k string) map[string]any {
	s, _ := m[k].(map[string]any)
	return s
}

func tipoLancamento(a map[string]any) string {
	if str(a, "tipo") == "receber" {
		return "receber"
	}
	return "pagar"
}

var permitidas = []permitida{
	{Nome: "criar_lancamento", Modulo: acesso.IAFinanceiro, Classe: "financeiro", Risco: aprovacaomcp.RiscoMedio, Perms: "financeiro.pagar.criar|financeiro.receber.criar",
		Titulo: func(a map[string]any) string {
			if tipoLancamento(a) == "receber" {
				return "Criar conta a receber"
			}
			return "Criar conta a pagar"
		},
		Exata: func(a map[string]any) string { return "financeiro." + tipoLancamento(a) + ".criar" },
		Veta: func(a map[string]any) string {
			// «baixa» fica fora do v1: o Assistente cria a conta em aberto, quem paga ou recebe é a pessoa na tela.
			c := sub(a, "campos")
			if b, _ := c["pago"].(bool); b {
				return "O Assistente não registra baixas: crie a conta em aberto e registre a baixa pela tela."
			}
			if c["baixa"] != nil || str(c, "data_pagamento") != "" {
				return "O Assistente não registra baixas: crie a conta em aberto e registre a baixa pela tela."
			}
			return ""
		},
		Link: func(a, r map[string]any) string {
			if id := str(r, "id"); id != "" {
				return "/financeiro/" + map[string]string{"pagar": "contas-a-pagar", "receber": "contas-a-receber"}[tipoLancamento(a)] + "/" + id
			}
			return ""
		}},
	{Nome: "criar_orcamento", Modulo: acesso.IAVendas, Titulo: fixo("Criar orçamento"), Classe: "vendas_compras", Risco: aprovacaomcp.RiscoMedio, Perms: "vendas.orcamentos.criar",
		Link: func(a, r map[string]any) string { return linkID("/orcamentos/", r) }},
	{Nome: "criar_cliente", SemValor: true, Modulo: acesso.IACadastros, Titulo: fixo("Criar cliente"), Classe: "cadastros", Risco: aprovacaomcp.RiscoBaixo, Perms: "cadastros.clientes.criar",
		Link: func(a, r map[string]any) string { return linkID("/cadastros/clientes/", r) }},
	{Nome: "criar_fornecedor", SemValor: true, Modulo: acesso.IACadastros, Titulo: fixo("Criar fornecedor"), Classe: "cadastros", Risco: aprovacaomcp.RiscoBaixo, Perms: "cadastros.fornecedores.criar",
		Link: func(a, r map[string]any) string { return linkID("/cadastros/fornecedores/", r) }},
	{Nome: "atualizar_cliente", SemValor: true, Modulo: acesso.IACadastros, Titulo: fixo("Alterar cliente"), Classe: "cadastros", Risco: aprovacaomcp.RiscoBaixo, Perms: "cadastros.clientes.editar",
		Link: func(a, r map[string]any) string { return linkID("/cadastros/clientes/", r) }},
	{Nome: "criar_cotacao", SemValor: true, Modulo: acesso.IAEstoque, Titulo: fixo("Criar cotação"), Classe: "vendas_compras", Risco: aprovacaomcp.RiscoBaixo, Perms: "estoque.cotacoes.criar",
		Link: func(a, r map[string]any) string { return linkID("/estoque/cotacoes/", r) }},
	{Nome: "fazer_ajuste_estoque", Modulo: acesso.IAEstoque, Titulo: fixo("Ajustar estoque"), Classe: "estoque", Risco: aprovacaomcp.RiscoBaixo, Perms: "estoque.ajustes.criar",
		Link: func(a, r map[string]any) string { return "/estoque/ajustes" }},
}

func linkID(base string, r map[string]any) string {
	if id := str(r, "id"); id != "" {
		return base + id
	}
	return ""
}

// locais são ações que SÓ a Conversa que opera o ERP (CO-02) propõe, a partir de um comando que a própria pessoa digitou ou falou e
// que o interpretador local entendeu. O modelo nunca as vê: não entram em «disponiveis», então a conversa livre com a IA continua sem
// poder propor baixa, transferência ou compra. Passam pelo mesmo caminho de proposta, cartão, confirmação humana e service do MCP.
var locais = []permitida{
	{Nome: "baixar_lancamento", Modulo: acesso.IAFinanceiro, Classe: "financeiro", Risco: aprovacaomcp.RiscoMedio, Perms: "financeiro.baixar",
		Titulo: func(a map[string]any) string {
			if tipoLancamento(a) == "receber" {
				return "Baixar conta a receber"
			}
			return "Baixar conta a pagar"
		},
		Exata: func(a map[string]any) string { return "financeiro." + tipoLancamento(a) + ".ver" },
		Link: func(a, r map[string]any) string {
			if id := str(r, "id"); id != "" {
				return "/financeiro/" + map[string]string{"pagar": "contas-a-pagar", "receber": "contas-a-receber"}[tipoLancamento(a)] + "/" + id
			}
			return ""
		}},
	// SemValor: a transferência move saldo entre as lojas da própria empresa e não paga nem recebe dinheiro (decisão registrada em PENDENCIAS.md)
	{Nome: "transferir_estoque", SemValor: true, Modulo: acesso.IAEstoque, Titulo: fixo("Transferir estoque entre lojas"), Classe: "estoque", Risco: aprovacaomcp.RiscoMedio, Perms: "estoque.transferencias.criar",
		Link: func(a, r map[string]any) string { return "/estoque/transferencias" }},
	{Nome: "lancar_compra", Modulo: acesso.IAEstoque, Titulo: fixo("Lançar pedido de compra"), Classe: "vendas_compras", Risco: aprovacaomcp.RiscoMedio, Perms: "estoque.compras.criar",
		Link: func(a, r map[string]any) string {
			if id := str(r, "id"); id != "" {
				return "/estoque/compras-produtos/" + id + "/editar"
			}
			return ""
		}},
	{Nome: "criar_compromisso", SemValor: true, Modulo: acesso.IACRM, Titulo: fixo("Criar compromisso na agenda"), Classe: "sistema", Risco: aprovacaomcp.RiscoBaixo, Perms: "agenda.editar",
		Link: func(a, r map[string]any) string { return "/agenda" }},
	{Nome: "criar_lembrete", SemValor: true, Modulo: acesso.IACRM, Titulo: fixo("Criar lembrete na agenda"), Classe: "sistema", Risco: aprovacaomcp.RiscoBaixo, Perms: "agenda.editar",
		Link: func(a, r map[string]any) string { return "/agenda" }},
	{Nome: "criar_tarefa", SemValor: true, Modulo: acesso.IACRM, Titulo: fixo("Criar tarefa na agenda"), Classe: "sistema", Risco: aprovacaomcp.RiscoBaixo, Perms: "agenda.editar",
		Link: func(a, r map[string]any) string { return "/agenda" }},
}

func permitidaPor(nome string) (permitida, bool) {
	for _, p := range permitidas {
		if p.Nome == nome {
			return p, true
		}
	}
	for _, p := range locais {
		if p.Nome == nome {
			return p, true
		}
	}
	return permitida{}, false
}

// ProporLocal registra uma proposta para a Conversa (CO-02): os argumentos vieram do interpretador local, não do modelo. Confere a
// permissão da pessoa, a classe da empresa e o esquema da ferramenta do MCP, monta o cartão e grava a proposta em ia_acoes. Nada é
// gravado no negócio: só Confirmar executa.
func (s *Service) ProporLocal(ctx context.Context, nome string, args map[string]any) (IAAcao, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || !p.Can(PermAgir) {
		return IAAcao{}, apperr.Forbidden("O seu grupo de acesso não deixa o Assistente propor ações. Faça pela tela.")
	}
	x, achou := permitidaPor(nome)
	if _, existe := s.porNome[nome]; !achou || !existe {
		return IAAcao{}, apperr.Conflict("Esta ação não está disponível agora.")
	}
	if s.aprov != nil {
		if m, err := s.aprov.ModoDaClasse(ctx, x.Classe); err == nil && m == aprovacaomcp.ModoBloquear {
			return IAAcao{}, apperr.Conflict("A empresa bloqueou este tipo de ação para o Assistente. Faça pela tela.")
		}
	}
	if err := s.exigirPermissao(ctx, x, args); err != nil {
		return IAAcao{}, err
	}
	raw, _ := json.Marshal(args)
	st := &estadoMensagem{}
	if _, err := s.propor(ctx, st, x, raw); err != nil {
		if _, ok := apperr.As(err); ok {
			return IAAcao{}, err
		}
		return IAAcao{}, apperr.InvalidMsg(err.Error())
	}
	if len(st.acoes) == 0 {
		return IAAcao{}, apperr.Conflict("Não foi possível montar a proposta.")
	}
	return st.acoes[0], nil
}

// nomeProposta é o nome que o modelo vê: deixa claro que a ferramenta só propõe.
func nomeProposta(nome string) string { return "propor_" + nome }

// ---------- Tipos da API (prefixo IA: nomes de schema únicos no projeto) ----------

type IALinha struct {
	Rotulo   string `json:"rotulo"`
	Valor    string `json:"valor"`
	Caminho  string `json:"caminho" doc:"Onde o campo mora nos argumentos (para Editar)"`
	Editavel bool   `json:"editavel"`
}

type IACartao struct {
	Titulo     string    `json:"titulo"`
	Ferramenta string    `json:"ferramenta"`
	Risco      string    `json:"risco" enum:"baixo,medio,alto"`
	Linhas     []IALinha `json:"linhas"`
	Avisos     []string  `json:"avisos"`
}

type IAResultado struct {
	ID    string `json:"id,omitempty" required:"false"`
	Link  string `json:"link,omitempty" required:"false" doc:"Tela do Nitrous onde o registro criado aparece"`
	Texto string `json:"texto"`
}

type IAAcao struct {
	ID           uuid.UUID    `json:"id"`
	ConversaID   *uuid.UUID   `json:"conversa_id,omitempty" required:"false"`
	Ferramenta   string       `json:"ferramenta"`
	Estado       string       `json:"estado" enum:"proposta,executando,confirmada,cancelada,expirada,falhou"`
	Cartao       IACartao     `json:"cartao"`
	Resultado    *IAResultado `json:"resultado,omitempty" required:"false"`
	Erro         string       `json:"erro,omitempty" required:"false"`
	SubstituiID  *uuid.UUID   `json:"substitui_id,omitempty" required:"false"`
	ExpiraEm     time.Time    `json:"expira_em"`
	CriadaEm     time.Time    `json:"criada_em"`
	ConfirmadaEm *time.Time   `json:"confirmada_em,omitempty" required:"false"`
}

type IAConfirmacao struct {
	Executada bool   `json:"executada"`
	Mudou     bool   `json:"mudou" doc:"Os dados mudaram desde que o cartão foi mostrado: nada foi executado; confira o cartão atualizado e confirme novamente"`
	Acao      IAAcao `json:"acao"`
}

type IACampo struct {
	Caminho string `json:"caminho" minLength:"1" maxLength:"200"`
	Valor   string `json:"valor" maxLength:"500"`
}

type IAEditarInput struct {
	Campos []IACampo `json:"campos" minItems:"1" maxItems:"40"`
}

// ---------- Ferramentas oferecidas ao modelo ----------

type estadoMensagem struct {
	conversa uuid.UUID
	acoes    []IAAcao
	n        int
}

// disponiveis diz quais ferramentas de escrita da lista curta esta pessoa pode PROPOR agora: a ferramenta existe, a pessoa tem a
// permissão, a classe não está bloqueada pela empresa e a conversa é de uma pessoa (nunca de uma chave de API).
func (s *Service) disponiveis(ctx context.Context) []permitida {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || !p.Can(PermAgir) {
		return nil
	}
	var out []permitida
	modos := map[string]string{}
	for _, x := range permitidas {
		if acesso.ExigirFerramentaIA(ctx, acesso.IATipoProposta, x.Nome) != nil {
			continue
		}
		if _, existe := s.porNome[x.Nome]; !existe || !acesso.PodeAcao(ctx, x.Perms) {
			continue
		}
		if _, visto := modos[x.Classe]; !visto {
			m := aprovacaomcp.ModoPedir
			if s.aprov != nil {
				if mm, err := s.aprov.ModoDaClasse(ctx, x.Classe); err == nil {
					m = mm
				}
			}
			modos[x.Classe] = m
		}
		if modos[x.Classe] == aprovacaomcp.ModoBloquear {
			continue
		}
		out = append(out, x)
	}
	return out
}

// ferramentasDePropostas monta, para esta mensagem, as ferramentas «propor_*»: elas validam e registram a proposta, nunca gravam no negócio.
func (s *Service) ferramentasDePropostas(ctx context.Context, st *estadoMensagem) []ai.ToolDef {
	var out []ai.ToolDef
	for _, x := range s.disponiveis(ctx) {
		x := x
		base := s.porNome[x.Nome]
		desc := "PROPÕE «" + x.Titulo(nil) + "». Nada é gravado: o servidor mostra um cartão de confirmação à pessoa, que decide. " +
			"Antes de propor, use as ferramentas de busca para achar os ids (nunca invente ids) e confira os valores. " + base.Description
		out = append(out, ai.ToolDef{Tool: ai.Tool{Name: nomeProposta(x.Nome), Description: desc, Schema: base.Schema}, Run: func(ctx context.Context, args json.RawMessage) (any, error) {
			return s.propor(ctx, st, x, args)
		}})
	}
	return out
}

// NomesDasPropostas são os nomes das ferramentas de proposta que o modelo pode ver (as da lista curta, sem as locais da Conversa), na ordem da lista.
func NomesDasPropostas() []string {
	nomes := make([]string, 0, len(permitidas))
	for _, x := range permitidas {
		nomes = append(nomes, nomeProposta(x.Nome))
	}
	return nomes
}

func decodificarArgs(raw json.RawMessage) (map[string]any, error) {
	if len(raw) > maxArgumentosBytes {
		return nil, fmt.Errorf("argumentos grandes demais (máximo %d KB)", maxArgumentosBytes>>10)
	}
	m := map[string]any{}
	if len(raw) == 0 || string(raw) == "null" {
		return m, nil
	}
	// UseNumber: número grande (acima de 2^53) não pode perder dígitos entre o que o modelo escreveu, o cartão e a execução.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("argumentos inválidos: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("argumentos inválidos: há texto após o JSON")
	}
	for k, v := range m {
		m[k] = numerosInteirosSemSufixo(v)
	}
	delete(m, "justificativa_pedido")
	// A chave de idempotência é do servidor (a própria ação): o modelo não escolhe, e o cartão não mostraria o que ela faz.
	delete(m, "idempotency_key")
	return m, nil
}

func (s *Service) validar(x permitida, args map[string]any) error {
	if x.Veta != nil {
		if msg := x.Veta(args); msg != "" {
			return fmt.Errorf("%s", msg)
		}
	}
	if v := s.esquemas[x.Nome]; v != nil {
		// O validador do esquema lê json.Number como texto: ele recebe os números como float64 (só para conferir tipo e limites;
		// o que se grava e executa continua com o número exato).
		conferir, err := numerosParaValidacao(args)
		if err != nil {
			return err
		}
		if err := v.Validate(conferir); err != nil {
			return fmt.Errorf("argumentos inválidos: %v", err)
		}
	}
	return nil
}

// numerosInteirosSemSufixo reescreve o json.Number de valor inteiro escrito como «2.0» ou «1e3» para «2» e «1000» (decimal exato):
// o float64 de antes já chegava assim ao serviço, e um campo int não lê «2.0». Número com fração real («12.50») fica como foi escrito.
func numerosInteirosSemSufixo(v any) any {
	switch x := v.(type) {
	case json.Number:
		t := string(x)
		if len(t) > 64 || !strings.ContainsAny(t, ".eE") {
			return x
		}
		d, err := decimal.NewFromString(t)
		if err != nil || d.Exponent() > 40 || d.Exponent() < -40 {
			return x
		}
		if d.IsInteger() || strings.ContainsAny(t, "eE") {
			return json.Number(d.String())
		}
	case map[string]any:
		for k, e := range x {
			x[k] = numerosInteirosSemSufixo(e)
		}
	case []any:
		for i, e := range x {
			x[i] = numerosInteirosSemSufixo(e)
		}
	}
	return v
}

// numerosParaValidacao copia o valor trocando json.Number por float64, que é o que o validador de JSON Schema entende como número.
func numerosParaValidacao(v any) (any, error) {
	switch x := v.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil || math.IsInf(f, 0) {
			return nil, fmt.Errorf("argumentos inválidos: número fora do limite: %s", x)
		}
		return f, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			n, err := numerosParaValidacao(e)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
		return out, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			n, err := numerosParaValidacao(e)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	}
	return v, nil
}

func (s *Service) exigirPermissao(ctx context.Context, x permitida, args map[string]any) error {
	ctx = perms.SemPlanoSe(ctx, perms.FerramentaSemPlano(x.Nome, args)) // SAAS-03
	if err := perms.Require(ctx, x.Perms); err != nil {
		return err
	}
	if x.Exata != nil {
		return perms.Require(ctx, x.Exata(args))
	}
	return nil
}

func (s *Service) propor(ctx context.Context, st *estadoMensagem, x permitida, raw json.RawMessage) (any, error) {
	if err := acesso.ExigirFerramentaIA(ctx, acesso.IATipoProposta, x.Nome); err != nil {
		return nil, err
	}
	p := authctx.Atual(ctx)
	if p.Tipo != "usuario" {
		return nil, fmt.Errorf("somente um usuário conectado pode receber propostas")
	}
	if st.n >= maxPropostasPorMsg {
		return nil, fmt.Errorf("limite de %d propostas por mensagem: solicite ao usuário que confirme estas primeiro", maxPropostasPorMsg)
	}
	args, err := decodificarArgs(raw)
	if err != nil {
		return nil, err
	}
	if err := s.exigirPermissao(ctx, x, args); err != nil {
		if e, ok := apperr.As(err); ok {
			return nil, fmt.Errorf("%s", e.Msg)
		}
		return nil, err
	}
	if err := s.validar(x, args); err != nil {
		return nil, err
	}
	var acao IAAcao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		cartao, err := s.montarCartao(ctx, tx, x, args)
		if err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		argsJSON, _ := json.Marshal(args)
		cartaoJSON, _ := json.Marshal(cartao)
		var criada, expira time.Time
		if err := tx.QueryRow(ctx, `INSERT INTO ia_acoes (id, tenant_id, conversa_id, usuario_id, ferramenta, argumentos, cartao, expira_em)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, now() + make_interval(secs => $7)) RETURNING created_at, expira_em`,
			id, num.UUIDOuNil(st.conversa), p.UserID, x.Nome, argsJSON, cartaoJSON, validadeProposta.Seconds()).Scan(&criada, &expira); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "ia_acao", id, "proposta", map[string]any{"ferramenta": x.Nome, "usuario_id": p.UserID, "titulo": cartao.Titulo}); err != nil {
			return err
		}
		acao = IAAcao{ID: id, ConversaID: num.UUIDOuNil(st.conversa), Ferramenta: x.Nome, Estado: EstadoProposta, Cartao: cartao, ExpiraEm: expira, CriadaEm: criada}
		return nil
	})
	if err != nil {
		return nil, err
	}
	st.n++
	st.acoes = append(st.acoes, acao)
	return map[string]any{
		"proposta_registrada": true,
		"acao_id":             acao.ID,
		"aviso":               "NADA foi gravado. O cartão de confirmação já está na tela da pessoa; ela precisa clicar em Confirmar. Diga só que a proposta está pronta para ela conferir. Nunca diga que foi feito.",
	}, nil
}

// ---------- Cartão ----------

var rotulos = map[string]string{
	"tipo": "Tipo", "tipo_pessoa": "Pessoa", "nome": "Nome", "descricao": "Descrição", "valor": "Valor", "vencimento": "Vencimento", "competencia": "Competência",
	"pessoa_id": "Pessoa", "fornecedor_id": "Fornecedor", "cliente_id": "Cliente", "item_id": "Produto", "quantidade": "Quantidade", "documento": "CPF/CNPJ",
	"plano_conta_id": "Plano de contas", "forma_pagamento_id": "Forma de pagamento", "conta_bancaria_id": "Conta bancária", "centro_custo_id": "Centro de custo",
	"observacao": "Observação", "observacoes": "Observações", "email": "E-mail", "telefone": "Telefone", "data": "Data", "prazo": "Prazo", "valor_unit": "Valor unitário",
	"situacao_id": "Situação", "fornecedores": "Fornecedores", "itens": "Itens", "campos": "", "obs_internas": "Observações internas", "obs_fornecedor": "Observação ao fornecedor",
	"parcelamento": "Parcelamento", "parcelas": "Parcelas", "loja_id": "Loja", "id": "Cadastro",
	"loja_origem_id": "Loja de origem", "loja_destino_id": "Loja de destino", "inicio": "Quando", "fim": "Até", "titulo": "Título", "local": "Local", "lembrete_min": "Avisar (min antes)", "data_emissao": "Emissão", "custo_unit": "Custo unitário", "pago": "Já pago",
}

var ocultos = map[string]bool{"versao": true, "atualizado_em": true, "idempotency_key": true, "justificativa_pedido": true}

func rotuloDe(chave string) string {
	if r, ok := rotulos[chave]; ok {
		return r
	}
	t := strings.ReplaceAll(chave, "_", " ")
	if t == "" {
		return chave
	}
	return texto.Capitalizar(t)
}

type folha struct {
	caminho string
	rotulo  string
	valor   any
}

func aplanar(prefixo, rotulo string, v any, out *[]folha) {
	if len(*out) >= maxLinhasCartao*2 {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		chaves := make([]string, 0, len(x))
		for k := range x {
			if !ocultos[k] {
				chaves = append(chaves, k)
			}
		}
		sort.Strings(chaves)
		for _, k := range chaves {
			cam := k
			if prefixo != "" {
				cam = prefixo + "." + k
			}
			r := rotuloDe(k)
			if r == "" {
				r = rotulo
			} else if rotulo != "" {
				r = rotulo + " › " + r
			}
			aplanar(cam, r, x[k], out)
		}
	case []any:
		for i, e := range x {
			aplanar(prefixo+"."+strconv.Itoa(i), rotulo+" "+strconv.Itoa(i+1), e, out)
		}
	case nil:
	case string:
		if x != "" {
			*out = append(*out, folha{prefixo, rotulo, x})
		}
	default:
		*out = append(*out, folha{prefixo, rotulo, x})
	}
}

// folhasDoCartao são as folhas que o cartão mostra (as primeiras maxLinhasCartao de aplanar); cortado diz que havia mais. É a única
// fonte do que o cartão lista: o cartão e as edições (definirCaminho) saem daqui.
func folhasDoCartao(args map[string]any) (fs []folha, cortado bool) {
	aplanar("", "", args, &fs)
	if len(fs) > maxLinhasCartao {
		return fs[:maxLinhasCartao], true
	}
	return fs, false
}

var tabelasDeNomes = []string{"pessoas", "itens", "plano_contas", "formas_pagamento", "contas_bancarias", "centros_custo", "lojas", "situacoes_pedido", "tabelas_preco", "situacoes_compra"}

// tabelasDeNomesCol são as que não chamam a coluna de «nome».
var tabelasDeNomesCol = map[string]string{"lancamentos": "descricao"}

// resolverNomes troca ids (uuid) pelo nome do cadastro da empresa; id que não existe aqui volta como «não encontrado».
func resolverNomes(ctx context.Context, tx pgx.Tx, folhas []folha) (map[string]string, error) {
	ids := map[string]bool{}
	for _, f := range folhas {
		if s, ok := f.valor.(string); ok {
			if _, err := uuid.Parse(s); err == nil {
				ids[s] = true
			}
		}
	}
	nomes := map[string]string{}
	if len(ids) == 0 {
		return nomes, nil
	}
	lista := make([]uuid.UUID, 0, len(ids))
	for s := range ids {
		lista = append(lista, uuid.MustParse(s))
	}
	todas := append([]string(nil), tabelasDeNomes...)
	for t := range tabelasDeNomesCol {
		todas = append(todas, t)
	}
	for _, t := range todas {
		col := "nome"
		if c, ok := tabelasDeNomesCol[t]; ok {
			col = c
		}
		rows, err := tx.Query(ctx, `SELECT id, `+col+` FROM `+t+` WHERE id = ANY($1)`, lista)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id uuid.UUID
			var nome string
			if err := rows.Scan(&id, &nome); err != nil {
				rows.Close()
				return nil, err
			}
			nomes[id.String()] = textoCartao(nome)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return nomes, nil
}

func valorTexto(v any) string {
	switch x := v.(type) {
	case string:
		return textoCartao(x)
	case bool:
		if x {
			return "Sim"
		}
		return "Não"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		// O texto que o modelo escreveu, sem perder dígitos acima de 2^53; notação científica («1e3») vira decimal comum, como o float64 dava.
		if strings.ContainsAny(string(x), "eE") {
			if d, err := decimal.NewFromString(string(x)); err == nil {
				return d.String()
			}
		}
		return textoCartao(string(x))
	}
	return textoCartao(fmt.Sprint(v))
}

// montarCartao é determinístico (mesmos argumentos e mesmos cadastros → mesmo cartão): é assim que a confirmação percebe que algo mudou.
func (s *Service) montarCartao(ctx context.Context, tx pgx.Tx, x permitida, args map[string]any) (IACartao, error) {
	aviso, err := s.conferirPropostaIA(ctx, tx, x.Nome, args)
	if err != nil {
		return IACartao{}, err
	}
	fs, cortado := folhasDoCartao(args)
	nomes, err := resolverNomes(ctx, tx, fs)
	if err != nil {
		return IACartao{}, err
	}
	c := IACartao{Titulo: x.Titulo(args), Ferramenta: x.Nome, Risco: x.Risco, Linhas: []IALinha{}, Avisos: []string{}}
	if aviso {
		c.Avisos = append(c.Avisos, "Este valor exige aprovação.")
	}
	for _, f := range fs {
		l := IALinha{Rotulo: f.rotulo, Caminho: f.caminho, Editavel: true}
		if t, ok := f.valor.(string); ok {
			if _, err := uuid.Parse(t); err == nil {
				l.Editavel = false // ids vêm das buscas do servidor: o cartão mostra o nome encontrado
				if n, achou := nomes[t]; achou {
					l.Valor = n
				} else {
					l.Valor = "(não encontrado nesta empresa)"
					c.Avisos = append(c.Avisos, "Um cadastro citado não foi encontrado nesta empresa: «"+l.Rotulo+"».")
				}
				c.Linhas = append(c.Linhas, l)
				continue
			}
		}
		l.Valor = valorTexto(f.valor)
		c.Linhas = append(c.Linhas, l)
	}
	if cortado {
		c.Avisos = append(c.Avisos, "Há mais campos do que o cartão mostra; confira na tela depois de confirmar.")
	}
	return c, nil
}

// ---------- Leitura, confirmar, editar, cancelar ----------

type linhaAcao struct {
	IAAcao
	usuarioID uuid.UUID
	args      json.RawMessage
}

const colunasAcao = `id, conversa_id, usuario_id, ferramenta, estado, cartao, argumentos, resultado, COALESCE(erro, ''), substitui_id, expira_em, created_at, confirmada_em`

func lerAcao(row pgx.Row) (linhaAcao, error) {
	var a linhaAcao
	var cartao, resultado []byte
	if err := row.Scan(&a.ID, &a.ConversaID, &a.usuarioID, &a.Ferramenta, &a.Estado, &cartao, &a.args, &resultado, &a.Erro, &a.SubstituiID, &a.ExpiraEm, &a.CriadaEm, &a.ConfirmadaEm); err != nil {
		return a, err
	}
	_ = json.Unmarshal(cartao, &a.Cartao)
	if a.Cartao.Linhas == nil {
		a.Cartao.Linhas = []IALinha{}
	}
	if a.Cartao.Avisos == nil {
		a.Cartao.Avisos = []string{}
	}
	if len(resultado) > 0 {
		var r IAResultado
		if json.Unmarshal(resultado, &r) == nil {
			a.Resultado = &r
		}
	}
	return a, nil
}

// expirarVencidas marca como vencidas as propostas passadas de 10 minutos (rodada quando alguém lê: lista, detalhe e conversa).
// É o único lugar que marca `expirada`: quem devolve erro dentro de `db.Tx` desfaz qualquer escrita, então a recusa
// de uma proposta vencida (`recusaPorEstado`) não grava nada; a marcação vem na próxima leitura.
func expirarVencidas(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'expirada' WHERE estado = 'proposta' AND expira_em <= now()`)
	return err
}

func (s *Service) ListarAcoes(ctx context.Context, estado string) ([]IAAcao, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, "ia.usar|ia.ver"); err != nil {
		return nil, err
	}
	var out []IAAcao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := expirarVencidas(ctx, tx); err != nil {
			return err
		}
		// Pessoa: as próprias propostas. Agente (MCP, com ia.ver): só o resumo das da empresa, sem os campos do cartão.
		q := `SELECT ` + colunasAcao + ` FROM ia_acoes WHERE ($1 = '' OR estado = $1) AND ($2::uuid IS NULL OR usuario_id = $2) ORDER BY created_at DESC LIMIT 100`
		var dono any
		if p.Tipo == "usuario" {
			dono = p.UserID
		}
		rows, err := tx.Query(ctx, q, estado, dono)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := lerAcao(rows)
			if err != nil {
				return err
			}
			if p.Tipo != "usuario" {
				a.Cartao.Linhas, a.Resultado = []IALinha{}, nil
			}
			out = append(out, a.IAAcao)
		}
		return rows.Err()
	})
	if out == nil {
		out = []IAAcao{}
	}
	return out, err
}

func (s *Service) ObterAcao(ctx context.Context, id uuid.UUID) (IAAcao, error) {
	if err := perms.Require(perms.SemPlano(ctx), "ia.usar"); err != nil {
		return IAAcao{}, err
	}
	var a linhaAcao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		if e = expirarVencidas(ctx, tx); e != nil {
			return
		}
		a, e = lerAcao(tx.QueryRow(ctx, `SELECT `+colunasAcao+` FROM ia_acoes WHERE id = $1`, id))
		return
	})
	if err != nil {
		return IAAcao{}, donaOuNaoAchou(ctx, a, err)
	}
	if err := donaOuNaoAchou(ctx, a, nil); err != nil {
		return IAAcao{}, err
	}
	return a.IAAcao, nil
}

// donaOuNaoAchou: a ação é só de quem pediu; para os outros ela não existe.
func donaOuNaoAchou(ctx context.Context, a linhaAcao, err error) error {
	if err != nil {
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Ação")
		}
		return err
	}
	p := authctx.Atual(ctx)
	if a.usuarioID != p.UserID {
		return apperr.NotFound("Ação")
	}
	return nil
}

func carregarPropria(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (linhaAcao, error) {
	q := `SELECT ` + colunasAcao + ` FROM ia_acoes WHERE id = $1`
	if trava {
		q += ` FOR UPDATE`
	}
	a, err := lerAcao(tx.QueryRow(ctx, q, id))
	return a, donaOuNaoAchou(ctx, a, err)
}

func recusaPorEstado(a linhaAcao) error {
	switch a.Estado {
	case EstadoProposta:
		if time.Now().After(a.ExpiraEm) {
			return apperr.ConflictCode("acao_expirada", "Esta proposta expirou após 10 minutos. Solicite novamente ao Assistente.")
		}
		return nil
	case EstadoExpirada:
		return apperr.ConflictCode("acao_expirada", "Esta proposta expirou após 10 minutos. Solicite novamente ao Assistente.")
	case EstadoConfirmada, estadoExecutando:
		return apperr.ConflictCode("acao_ja_confirmada", "Esta ação já foi confirmada.")
	}
	return apperr.ConflictCode("acao_encerrada", "Esta ação não aguarda mais confirmação.")
}

func (s *Service) Cancelar(ctx context.Context, id uuid.UUID) (IAAcao, error) {
	if err := perms.RequireHumano(perms.SemPlano(ctx), "ia.usar", "Somente um usuário conectado pode cancelar uma ação do Assistente."); err != nil {
		return IAAcao{}, err
	}
	var a linhaAcao
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		if a, e = carregarPropria(ctx, tx, id, true); e != nil {
			return
		}
		if a.Estado != EstadoProposta {
			return recusaPorEstado(a)
		}
		a.Estado = EstadoCancelada
		return cancelarTx(ctx, tx, id, a.Ferramenta)
	})
	return a.IAAcao, err
}

func cancelarTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, ferramenta string) error {
	if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'cancelada' WHERE id = $1`, id); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "ia_acao", id, "cancelada", map[string]any{"ferramenta": ferramenta})
}

// descartarPropostas cancela as propostas de uma resposta que não chegou à pessoa: sem o cartão na tela não há o que confirmar, e no
// WhatsApp e no Telegram um «sim» depois não pode confirmar o que não foi mostrado. São as recém-criadas nesta mesma chamada.
func (s *Service) descartarPropostas(ctx context.Context, acoes []IAAcao) {
	if len(acoes) == 0 {
		return
	}
	_ = s.db.TxRegistrando(ctx, "descartar propostas sem cartão", func(tx pgx.Tx) error {
		for _, a := range acoes {
			if err := cancelarTx(ctx, tx, a.ID, a.Ferramenta); err != nil {
				return err
			}
		}
		return nil
	})
}

// Editar muda campos do cartão (sem voltar ao modelo, custo zero): revalida e gera uma proposta nova encadeada à antiga.
func (s *Service) Editar(ctx context.Context, id uuid.UUID, in IAEditarInput) (IAAcao, error) {
	if err := perms.RequireHumano(ctx, PermAgir, "Somente um usuário conectado pode editar uma ação do Assistente."); err != nil {
		return IAAcao{}, err
	}
	p := authctx.Atual(ctx)
	var nova IAAcao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		a, err := carregarPropria(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if a.Estado != EstadoProposta || time.Now().After(a.ExpiraEm) {
			return recusaPorEstado(a)
		}
		x, ok := permitidaPor(a.Ferramenta)
		if !ok {
			return apperr.Conflict("Esta ferramenta não está mais na lista do Assistente.")
		}
		args, err := decodificarArgs(a.args)
		if err != nil {
			return apperr.InvalidMsg(err.Error())
		}
		for _, c := range in.Campos {
			if err := definirCaminho(args, strings.Split(c.Caminho, "."), c.Valor); err != nil {
				return apperr.Invalid(map[string]string{c.Caminho: err.Error()})
			}
		}
		if err := s.exigirPermissao(ctx, x, args); err != nil {
			return err
		}
		if err := s.validar(x, args); err != nil {
			return apperr.InvalidMsg(err.Error())
		}
		cartao, err := s.montarCartao(ctx, tx, x, args)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'cancelada', erro = 'Substituída por uma edição' WHERE id = $1`, id); err != nil {
			return err
		}
		novoID := uuid.Must(uuid.NewV7())
		argsJSON, _ := json.Marshal(args)
		cartaoJSON, _ := json.Marshal(cartao)
		var criada, expira time.Time
		if err := tx.QueryRow(ctx, `INSERT INTO ia_acoes (id, tenant_id, conversa_id, usuario_id, ferramenta, argumentos, cartao, substitui_id, expira_em)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, now() + make_interval(secs => $8)) RETURNING created_at, expira_em`,
			novoID, a.ConversaID, p.UserID, a.Ferramenta, argsJSON, cartaoJSON, id, validadeProposta.Seconds()).Scan(&criada, &expira); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "ia_acao", novoID, "editada", map[string]any{"ferramenta": a.Ferramenta, "substitui_id": id}); err != nil {
			return err
		}
		nova = IAAcao{ID: novoID, ConversaID: a.ConversaID, Ferramenta: a.Ferramenta, Estado: EstadoProposta, Cartao: cartao, SubstituiID: &id, ExpiraEm: expira, CriadaEm: criada}
		return nil
	})
	return nova, err
}

// definirCaminho troca o valor de uma folha que já existe (não cria campos novos), mantendo o tipo que ela tinha. Só edita o que o
// cartão mostra (folhasDoCartao): campo oculto (versao, atualizado_em), texto vazio e o que passou do limite de linhas não se editam.
func definirCaminho(raiz map[string]any, caminho []string, valor string) error {
	mostra := func() error {
		visiveis, _ := folhasDoCartao(raiz)
		cam := strings.Join(caminho, ".")
		for _, f := range visiveis {
			if f.caminho == cam {
				return nil
			}
		}
		return fmt.Errorf("este campo não aparece no cartão e não se edita")
	}
	var atual any = raiz
	for i, seg := range caminho {
		ultimo := i == len(caminho)-1
		switch c := atual.(type) {
		case map[string]any:
			v, existe := c[seg]
			if !existe {
				return fmt.Errorf("campo não existe nesta proposta")
			}
			if ultimo {
				if err := mostra(); err != nil {
					return err
				}
				n, err := converterComoOriginal(v, valor)
				if err != nil {
					return err
				}
				c[seg] = n
				return nil
			}
			atual = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(c) {
				return fmt.Errorf("posição inválida")
			}
			if ultimo {
				if err := mostra(); err != nil {
					return err
				}
				n, err := converterComoOriginal(c[idx], valor)
				if err != nil {
					return err
				}
				c[idx] = n
				return nil
			}
			atual = c[idx]
		default:
			return fmt.Errorf("caminho inválido")
		}
	}
	return fmt.Errorf("caminho inválido")
}

func converterComoOriginal(original any, valor string) (any, error) {
	switch original.(type) {
	case string:
		if _, err := uuid.Parse(valor); err == nil {
			return nil, fmt.Errorf("ids não se editam no cartão")
		}
		return valor, nil
	case float64, json.Number:
		d, ok := num.Texto(valor)
		if !ok {
			return nil, fmt.Errorf("informe um número")
		}
		return num.JSONNumber(d), nil
	case bool:
		switch strings.ToLower(strings.TrimSpace(valor)) {
		case "true", "sim":
			return true, nil
		case "false", "não", "nao":
			return false, nil
		}
		return nil, fmt.Errorf("informe sim ou não")
	}
	return nil, fmt.Errorf("este campo não se edita no cartão")
}

// Confirmar é o único caminho que executa uma proposta. Exige uma pessoa logada, dona da proposta, com a permissão da ferramenta.
func (s *Service) Confirmar(ctx context.Context, id uuid.UUID) (IAConfirmacao, error) {
	if err := perms.RequireHumano(ctx, PermAgir, "Somente um usuário conectado pode confirmar uma ação do Assistente."); err != nil {
		return IAConfirmacao{}, err
	}
	p := authctx.Atual(ctx)
	var a linhaAcao
	var x permitida
	var mudou, negada bool
	// 1. confere tudo de novo e reserva a execução (uma só vez)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if a, err = carregarPropria(ctx, tx, id, true); err != nil {
			return err
		}
		// A transação desfaz o que gravar antes de um erro: quem precisa gravar a falha faz fora da transação. Por isso a recusa
		// só devolve o conflito (acao_expirada); o estado «expirada» é gravado por expirarVencidas na próxima leitura.
		if err := recusaPorEstado(a); err != nil {
			return err
		}
		var ok bool
		if x, ok = permitidaPor(a.Ferramenta); !ok {
			return apperr.Conflict("Esta ferramenta não está mais na lista do Assistente.")
		}
		args, err := decodificarArgs(a.args)
		if err != nil {
			return apperr.InvalidMsg(err.Error())
		}
		if _, e := s.conferirPropostaIA(ctx, tx, x.Nome, args); e != nil {
			if _, ok := apperr.As(e); !ok {
				return e
			}
			negada = true
			// §28: o perfil mudou depois da proposta. A ferramenta que saiu do perfil já foi contada em conferirPropostaIA.
			if !acesso.ForaDoPerfilIA(e) {
				acesso.MedirRecusaIA("versao", authctx.Atual(ctx).Canal)
			}
			_, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado='falhou',erro='perfil_ia_mudou' WHERE id=$1`, id)
			return err
		}
		if err := s.exigirPermissao(ctx, x, args); err != nil {
			return err
		}
		if s.aprov != nil {
			if m, err := s.aprov.ModoDaClasse(ctx, x.Classe); err == nil && m == aprovacaomcp.ModoBloquear {
				return apperr.Conflict("A empresa bloqueou este tipo de ação para o Assistente. Faça pela tela.")
			}
		}
		if err := s.validar(x, args); err != nil {
			return apperr.InvalidMsg(err.Error())
		}
		cartao, err := s.montarCartao(ctx, tx, x, args)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(cartao, a.Cartao) {
			// Os dados mudaram desde o cartão que a pessoa viu: não executa; devolve o cartão atualizado para ela conferir.
			cj, _ := json.Marshal(cartao)
			if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET cartao = $2, expira_em = now() + make_interval(secs => $3) WHERE id = $1`, id, cj, validadeProposta.Seconds()); err != nil {
				return err
			}
			a.Cartao, mudou = cartao, true
			return audit.Log(ctx, tx, "ia_acao", id, "cartao_atualizado", map[string]any{"ferramenta": a.Ferramenta})
		}
		if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'executando', confirmada_em = now() WHERE id = $1 AND estado = 'proposta'`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "ia_acao", id, "confirmada", map[string]any{"ferramenta": a.Ferramenta, "proposto_por": a.usuarioID, "confirmado_por": p.UserID})
	})
	if err != nil {
		return IAConfirmacao{}, err
	}
	if negada {
		return IAConfirmacao{}, apperr.ConflictCode("perfil_ia_mudou", "O perfil de IA mudou. Faça uma nova proposta.")
	}
	if mudou {
		return IAConfirmacao{Mudou: true, Acao: a.IAAcao}, nil
	}

	// 2. executa pelo mesmo service da tela, sob a sessão de quem confirmou
	pr := p
	pr.Canal = "ia"
	ectx := authctx.With(ctx, pr)
	res, runErr := s.executar(ectx, x, a.args, a.ID)

	// 3. grava o desfecho
	var out IAAcao
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if runErr != nil {
			var msg string
			if e, ok := apperr.As(runErr); ok {
				msg = e.Msg
				// Recusa de regra (nada foi gravado): a proposta volta para a pessoa corrigir (Editar) e tentar de novo.
				if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'proposta', erro = $2 WHERE id = $1`, id, msg); err != nil {
					return err
				}
				a.Estado = EstadoProposta
			} else {
				if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'falhou', erro = $2 WHERE id = $1`, id, "Erro interno ao executar a ação."); err != nil {
					return err
				}
				a.Estado = EstadoFalhou
				msg = "Erro interno ao executar a ação."
			}
			a.Erro = msg
			return audit.Log(ctx, tx, "ia_acao", id, "falhou", map[string]any{"ferramenta": a.Ferramenta, "erro": msg})
		}
		rj, _ := json.Marshal(res)
		if _, err := tx.Exec(ctx, `UPDATE ia_acoes SET estado = 'confirmada', resultado = $2, erro = NULL WHERE id = $1`, id, rj); err != nil {
			return err
		}
		a.Estado, a.Resultado, a.Erro = EstadoConfirmada, &res, ""
		return audit.Log(ctx, tx, "ia_acao", id, "executada", map[string]any{"ferramenta": a.Ferramenta, "resultado_id": res.ID})
	})
	if err != nil {
		return IAConfirmacao{}, err
	}
	out = a.IAAcao
	if runErr != nil {
		return IAConfirmacao{Acao: out}, runErr
	}
	now := time.Now()
	out.ConfirmadaEm = &now
	return IAConfirmacao{Executada: true, Acao: out}, nil
}

func (s *Service) executar(ctx context.Context, x permitida, raw json.RawMessage, acaoID uuid.UUID) (IAResultado, error) {
	t, ok := s.porNome[x.Nome]
	if !ok || t.ReadOnly {
		return IAResultado{}, apperr.Conflict("Esta ferramenta não está disponível agora.")
	}
	if s.guarda != nil {
		if err := s.guarda(ctx); err != nil {
			return IAResultado{}, err
		}
	}
	args, _ := decodificarArgs(raw)
	// criar_orcamento aceita uma chave de idempotência: a própria ação, para uma repetição nunca duplicar o documento.
	if x.Nome == "criar_orcamento" || x.Nome == "lancar_compra" {
		if _, tem := args["idempotency_key"]; !tem {
			args["idempotency_key"] = acaoID.String()
		}
	}
	corpo, _ := json.Marshal(args)
	r, err := t.Run(ctx, corpo)
	if err != nil {
		return IAResultado{}, err
	}
	b, _ := json.Marshal(r)
	var res map[string]any
	_ = json.Unmarshal(b, &res)
	argsMap, _ := decodificarArgs(raw)
	out := IAResultado{ID: str(res, "id"), Texto: x.Titulo(argsMap) + ": feito."}
	if x.Link != nil {
		out.Link = x.Link(argsMap, res)
	}
	return out, nil
}

// ---------- Validação por JSON Schema ----------

func compilarEsquema(raw json.RawMessage) *jsonschema.Resolved {
	var sc jsonschema.Schema
	if len(raw) == 0 || json.Unmarshal(raw, &sc) != nil {
		return nil
	}
	r, err := sc.Resolve(nil)
	if err != nil {
		return nil
	}
	return r
}
