// Package mcpserver expõe o ERP para agentes de IA via MCP (Model Context Protocol).
// As ferramentas são definidas uma vez e servem a dois canais: o servidor MCP (agentes externos)
// e o assistente interno (pacote ai). Elas chamam os mesmos services da API HTTP: mesmas regras,
// permissões, RLS e auditoria.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/ai"
	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/avisos"
	"nitrous/api/internal/buscaglobal"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/catalogo"
	"nitrous/api/internal/cobranca"
	"nitrous/api/internal/comunicados"
	"nitrous/api/internal/concorrentes"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/consultas"
	"nitrous/api/internal/contabilidade"
	"nitrous/api/internal/conversa"
	"nitrous/api/internal/dadosexemplo"
	"nitrous/api/internal/emailconfig"
	"nitrous/api/internal/entradaxml"
	"nitrous/api/internal/entregas"
	"nitrous/api/internal/equipes"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/fidelidade"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/fiscal/tabelas"
	"nitrous/api/internal/flex"
	"nitrous/api/internal/frete"
	"nitrous/api/internal/google"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/iaresumo"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/liberacao"
	"nitrous/api/internal/marketing"
	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/migracao"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/onboarding"
	"nitrous/api/internal/painel"
	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/portal"
	"nitrous/api/internal/prospeccao"
	"nitrous/api/internal/registros"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/relatorios/agendados"
	"nitrous/api/internal/rotas"
	"nitrous/api/internal/satisfacao"
	"nitrous/api/internal/seguranca"
	"nitrous/api/internal/telegram"
	"nitrous/api/internal/vendas"
	"nitrous/api/internal/webhooks"
)

type TokenVerifier func(ctx context.Context, token string) (authctx.Principal, error)

type Deps struct {
	Fidelidade          *fidelidade.Service
	Marketing           *marketing.Service
	Avisos              *avisos.Service
	Planos              *planos.Service
	Mensalidades        *mensalidades.Service // SAAS-07
	Liberacao           *liberacao.Service    // MCP-71A: serviços do plano
	Registros           *registros.Service
	Busca               *buscaglobal.Service
	IAM                 *iam.Service
	Equipes             *equipes.Service // PERM-04
	Cadastros           *cadastros.Service
	Consultas           *consultas.Service
	Itens               *itens.Service
	Estoque             *estoque.Service
	Vendas              *vendas.Service
	Financeiro          *financeiro.Service
	Fiscal              *notas.Service
	NotasServico        *notasservico.Service
	Pacote              *pacote.Service
	Links               *linkpublico.Servico   // LINK-01: validade e cancelamento dos links públicos
	Obrigacoes          *calendario.Service    // FIS-03: calendário de obrigações fiscais (só leitura)
	Contabilidade       *contabilidade.Service // portal do contador: ferramentas contador_* (só para o principal «contador»)
	Migracao            *migracao.Service
	Relatorios          *relatorios.Service
	RelAgendados        *agendados.Service // REL-01: lista os envios agendados de relatórios (só leitura)
	Painel              *painel.Service
	Onboarding          *onboarding.Service
	DadosExemplo        *dadosexemplo.Service
	Numeracao           *numeracao.Service
	Eventos             *eventos.Service
	Cobranca            *cobranca.Service
	Portal              *portal.Service
	Satisfacao          *satisfacao.Service // NPS-01
	Condicoes           *condicoes.Service
	Entregas            *entregas.Service
	Aprovacao           *aprovacao.Service
	AprovacaoMCP        *aprovacaomcp.Service // P-01b: escrita de agentes com aprovação humana (nil: as ferramentas gravam na hora, como antes)
	Notificacoes        *notificacoes.Service
	EntradaXML          *entradaxml.Service
	Comunicados         *comunicados.Service // LX-12
	Seguranca           *seguranca.Service
	Webhooks            *webhooks.Service
	Mensageria          *mensageria.Service
	Telegram            *telegram.Service // CON-11: situação do Telegram da empresa (leitura)
	Rotas               *rotas.Service
	IA                  *assistente.Service // IA-01: gasto e propostas do Assistente (só leitura)
	Agenda              *agenda.Service
	Conversa            *conversa.Service // só o rascunho do «Anotar rápido» da Agenda (AG-10)
	IAResumo            *iaresumo.Service // IA-03: último resumo diário da pessoa (só leitura)
	Prospeccao          *prospeccao.Service
	Concorrentes        *concorrentes.Service
	Catalogo            *catalogo.Service // CAT-01: gerar_catalogo (link público; passa pela aprovação)
	Flex                *flex.Service
	Canais              *canais.Service
	Integracoes         *integracoes.Service
	Frete               *frete.Service
	Fechamento          *fechamento.Service     // MCP-31: só a leitura (consultar_fechamento_periodo)
	EmailConfig         *emailconfig.Service    // MCP-31: só a leitura, sem a senha (obter_config_emails)
	EmailTransporte     *emailconfig.Transporte // CON-09: só a leitura (obter_transporte_emails)
	Google              *google.Service         // CON-08: só a leitura (status_integracao_google)
	Verify              TokenVerifier
	ResourceMetadataURL string
	// Guarda confere, antes de toda ferramenta que grava, se a sessão ainda pode gravar (loja ativa, teste não vencido). Vazio = só a loja.
	Guarda func(ctx context.Context) error
}

const principalKey = "principal"

// Handler aceita chave de API ou access token OAuth. As permissões das tools
// vêm do principal; não se exige um escopo global que quebre chaves só de escrita.
func Handler(d Deps) http.Handler {
	srv, _ := Build(d)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	verifier := func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		p, err := d.Verify(ctx, token)
		if err != nil {
			if apperr.EhInfra(err) {
				// Falha do banco: 503 com Retry-After (o cliente tenta de novo), não 401 que o faria reautorizar nem apagar a chave.
				if httpapi.ClienteDesistiu(ctx, err) {
					return nil, errors.New("requisição cancelada")
				}
				slog.ErrorContext(ctx, "falha ao verificar o token MCP", "err", err)
				retry := httpapi.RetryIndisponivel
				if e, ok := apperr.As(err); ok {
					retry = e.Retry
				}
				if neg, ok := ctx.Value(acessoRecusadoKey{}).(*acessoRecusado); ok {
					neg.retry = retry
				}
				return nil, errors.New("serviço indisponível")
			}
			if e, _ := apperr.As(err); e != nil && (e.Code == "ip_negado" || e.Code == "email-nao-confirmado" || e.Code == "contexto_negado" || e.Code == httpapi.CodigoSuporte) {
				if neg, ok := ctx.Value(acessoRecusadoKey{}).(*acessoRecusado); ok {
					neg.msg, neg.codigo = e.Msg, e.Code
				}
			}
			return nil, auth.ErrInvalidToken
		}
		if p.Automacao {
			// a chave de automação só assina gatilhos em /v1/automacao: nada do MCP (nem os webhooks) fica ao alcance dela
			return nil, auth.ErrInvalidToken
		}
		observ.IdentificarHTTP(ctx, p)
		return &auth.TokenInfo{UserID: p.AtorID().String(), Expiration: time.Now().Add(time.Hour), Extra: map[string]any{principalKey: p}}, nil
	}
	bearer := auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{ResourceMetadataURL: d.ResourceMetadataURL})(h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		neg := &acessoRecusado{}
		bearer.ServeHTTP(&acessoRecusadoWriter{ResponseWriter: w, neg: neg}, r.WithContext(context.WithValue(r.Context(), acessoRecusadoKey{}, neg)))
	})
}

type acessoRecusadoKey struct{}

// acessoRecusado guarda os motivos que precisam chegar ao cliente como 403.
type acessoRecusado struct {
	msg, codigo string
	retry       time.Duration // > 0: o banco não respondeu; o 500 do SDK sai como 503 com Retry-After
}

// acessoRecusadoWriter troca o 401 do SDK por 403 para que o cliente mostre o motivo em vez de tentar reautorizar.
type acessoRecusadoWriter struct {
	http.ResponseWriter
	neg   *acessoRecusado
	subiu bool
}

func (w *acessoRecusadoWriter) WriteHeader(code int) {
	if code == http.StatusInternalServerError && w.neg.retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(limite.Segundos(w.neg.retry)))
		code = http.StatusServiceUnavailable
	}
	if code == http.StatusUnauthorized && w.neg.msg != "" {
		w.subiu = true
		w.Header().Del("WWW-Authenticate")
		if w.neg.codigo == "email-nao-confirmado" || w.neg.codigo == "contexto_negado" {
			w.Header().Set("Content-Type", "application/problem+json")
		}
		code = http.StatusForbidden
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *acessoRecusadoWriter) Write(b []byte) (int, error) {
	if w.subiu {
		if w.neg.codigo == "email-nao-confirmado" || w.neg.codigo == "contexto_negado" {
			err := json.NewEncoder(w.ResponseWriter).Encode(map[string]any{
				"type": "/problemas/" + w.neg.codigo, "title": http.StatusText(http.StatusForbidden),
				"status": http.StatusForbidden, "detail": w.neg.msg,
			})
			return len(b), err
		}
		if _, err := w.ResponseWriter.Write([]byte(w.neg.msg + "\n")); err != nil {
			return 0, err
		}
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

// principal recupera quem chamou a tool MCP e devolve um contexto pronto para os services.
func principal(ctx context.Context, req *mcp.CallToolRequest) (context.Context, error) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return nil, errors.New("não autenticado")
	}
	p, ok := req.Extra.TokenInfo.Extra[principalKey].(authctx.Principal)
	if !ok {
		return nil, errors.New("não autenticado")
	}
	p.Canal = "mcp"
	return authctx.With(ctx, p), nil
}

// erro converte erros de domínio em texto útil para o agente.
func erro(ctx context.Context, err error) error {
	if e, ok := apperr.As(err); ok {
		observ.CausaDoErro(ctx, "mcp", e) // a causa só vai para o log e o Sentry (MCP-32): o agente recebe só a frase, como antes
		acessolog.Recusa(ctx, e)          // PERM-27: a recusa (403) entra na trilha de acesso, em segundo plano
		if len(e.Fields) > 0 {
			return fmt.Errorf("%s %v", e.Msg, e.Fields)
		}
		return errors.New(e.Msg)
	}
	slog.ErrorContext(ctx, "mcp: erro interno", "err", err)
	return errors.New("erro interno ao executar a ação")
}

// erroDeFerramenta é o erro de erro() que ainda deixa ver o erro de domínio por baixo (apperr.As): quem executa a ferramenta por
// fora do protocolo MCP (a aprovação de um pedido, P-01b) precisa distinguir «sem permissão» de uma recusa de regra.
type erroComCausa struct {
	msg   string
	causa error
}

func (e erroComCausa) Error() string { return e.msg }
func (e erroComCausa) Unwrap() error { return e.causa }

func erroDeFerramenta(ctx context.Context, err error) error {
	if _, ok := apperr.As(err); ok {
		return erroComCausa{msg: erro(ctx, err).Error(), causa: err}
	}
	return erro(ctx, err)
}

// schemaOpts ensina o gerador de JSON Schema que uuid.UUID é texto (e não uma lista de bytes) e que decimal.Decimal sai como texto
// (sem isto ele é declarado objeto e a chamada falha na validação da saída).
var schemaOpts = &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[uuid.UUID]():       {Type: "string", Format: "uuid"},
	reflect.TypeFor[decimal.Decimal](): {Type: "string"},
	reflect.TypeFor[json.RawMessage](): {}, // JSON livre (o resultado e os argumentos de um pedido de aprovação)
}}

// esquemaDe gera o esquema JSON de T e preenche a descrição dos campos que não têm `jsonschema:"..."` com a tag `doc:"..."`
// do mesmo campo (a que a API HTTP/OpenAPI já usa): um texto só vale para as duas portas, sem copiar frase por ferramenta.
// A tag `jsonschema` do campo continua mandando quando existe.
func esquemaDe[T any]() (*jsonschema.Schema, error) {
	s, err := jsonschema.For[T](schemaOpts)
	if err != nil {
		return nil, err
	}
	descricaoDasTags(reflect.TypeFor[T](), s)
	return s, nil
}

var (
	enumsMu    sync.Mutex
	enumsSemTx []string
)

// conferirEnum anota o campo cujo `enum:"..."` tem valor que a descrição não cita: o esquema do MCP não leva o enum da tag
// (só o da API HTTP), então o agente só descobre os valores pelo texto.
func conferirEnum(t reflect.Type, f reflect.StructField, p *jsonschema.Schema) {
	enum := f.Tag.Get("enum")
	if enum == "" {
		return
	}
	for _, v := range strings.Split(enum, ",") {
		if v == "" || len(p.Enum) > 0 {
			continue
		}
		if !regexp.MustCompile(`(^|[^0-9A-Za-z_])` + regexp.QuoteMeta(v) + `($|[^0-9A-Za-z_])`).MatchString(p.Description) {
			enumsMu.Lock()
			enumsSemTx = append(enumsSemTx, t.String()+"."+f.Name+": valor "+v)
			enumsMu.Unlock()
		}
	}
}

// EnumsForaDaDescricao lista os campos de entrada cujo enum tem valor ausente da descrição (para o teste de paridade).
func EnumsForaDaDescricao() []string {
	enumsMu.Lock()
	defer enumsMu.Unlock()
	return slices.Sorted(slices.Values(slices.Compact(slices.Sorted(slices.Values(enumsSemTx)))))
}

// idTarefaNoInicio tira do texto que o agente lê o código de tarefa do projeto que a `doc` às vezes abre («OE-11: ...»).
var idTarefaNoInicio = regexp.MustCompile(`^[A-Z]{1,4}-\d+[a-z]?: `)

// nomeNoJSON é o nome do campo no JSON; false para o que não aparece (`json:"-"` ou struct embutida sem nome).
func nomeNoJSON(f reflect.StructField) (string, bool) {
	nome, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if nome == "-" || (f.Anonymous && nome == "") {
		return "", false
	}
	if nome == "" {
		nome = f.Name
	}
	return nome, true
}

func descricaoDasTags(t reflect.Type, s *jsonschema.Schema) {
	if s == nil {
		return
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		descricaoDasTags(t.Elem(), s.Items)
	case reflect.Map:
		descricaoDasTags(t.Elem(), s.AdditionalProperties)
	case reflect.Struct:
		for _, f := range reflect.VisibleFields(t) {
			nome, ok := nomeNoJSON(f)
			if !ok {
				continue
			}
			p := s.Properties[nome]
			if p == nil {
				continue
			}
			if doc := f.Tag.Get("doc"); p.Description == "" && doc != "" {
				p.Description = idTarefaNoInicio.ReplaceAllString(doc, "")
			}
			if valores := f.Tag.Get("mcpenum"); valores != "" && len(p.Enum) == 0 { // o agente vê a lista no esquema (DUP-156)
				for _, v := range strings.Split(valores, ",") {
					p.Enum = append(p.Enum, v)
				}
			}
			conferirEnum(t, f, p)
			tetosDasTags(f, p)
			descricaoDasTags(f.Type, p)
		}
	}
}

// tetosDasTags leva ao esquema do MCP os limites que a API HTTP já tem nas tags do mesmo campo (SEG-40): `maxItems` e `minItems`
// nas listas, `maxLength` e `minLength` no texto, `minimum` e `maximum` nos números (SEG-49). Sem isto o agente mandava a lista,
// o texto ou o número que quisesse e só o service (quando conferia) recusava; agora o próprio esquema recusa, igual à API. Os
// números das listas e textos moram nas constantes de platform/texto (as tags as repetem e TestLimites* reprova se divergirem).
// Tag ausente ou que não é número não muda nada.
func tetosDasTags(f reflect.StructField, p *jsonschema.Schema) {
	ft := f.Type
	for ft.Kind() == reflect.Pointer {
		ft = ft.Elem()
	}
	numero := func(tag string) *int {
		n, err := strconv.Atoi(f.Tag.Get(tag))
		if err != nil || n < 0 {
			return nil
		}
		return &n
	}
	switch ft.Kind() {
	case reflect.Slice, reflect.Array:
		if ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Uint8 {
			return // []byte vira texto em base64: o teto de itens não vale
		}
		if n := numero("maxItems"); n != nil && p.MaxItems == nil {
			p.MaxItems = n
		}
		if n := numero("minItems"); n != nil && p.MinItems == nil {
			p.MinItems = n
		}
		if p.Items != nil {
			faixaDasTags(f, ft.Elem(), p.Items) // como no Huma: minimum/maximum da lista de números vale para cada item
		}
	case reflect.String:
		if n := numero("maxLength"); n != nil && p.MaxLength == nil {
			p.MaxLength = n
		}
		if n := numero("minLength"); n != nil && p.MinLength == nil {
			p.MinLength = n
		}
	default:
		faixaDasTags(f, ft, p)
	}
}

// faixaDasTags copia `minimum` e `maximum` da tag para o esquema de um número (inteiro ou decimal, também atrás de ponteiro).
// O gerador já põe a faixa do tipo Go em int8/16/32 e uint*: a tag só vale se for mais apertada que ela (o Huma nem aceita tag
// fora da faixa do tipo). Nenhum campo usa exclusiveMinimum/exclusiveMaximum; o teste de guarda reprova se algum passar a usar.
func faixaDasTags(f reflect.StructField, t reflect.Type, p *jsonschema.Schema) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if k := t.Kind(); k < reflect.Int || k > reflect.Float64 {
		return
	}
	if n, err := strconv.ParseFloat(f.Tag.Get("minimum"), 64); err == nil && (p.Minimum == nil || n > *p.Minimum) {
		p.Minimum = &n
	}
	if n, err := strconv.ParseFloat(f.Tag.Get("maximum"), 64); err == nil && (p.Maximum == nil || n < *p.Maximum) {
		p.Maximum = &n
	}
}

type builder struct {
	ia      *assistente.Service
	s       *mcp.Server
	defs    []ai.ToolDef
	guarda  func(ctx context.Context) error // recusa tools que gravam quando a loja atual da sessão foi inativada
	porLoja map[string]bool                 // as que gravam num módulo por loja: a resposta diz a loja (TROCA-LOJA-63)

	aprov    *aprovacaomcp.Service   // P-01b
	escritas map[string]escritaMCP   // as ferramentas que gravam e passam pela aprovação
	nomes    map[string]bool         // nomes já registrados: mcp.AddTool troca a ferramenta de mesmo nome em silêncio (MCP-33)
	entradas map[string]reflect.Type // o tipo de entrada de cada ferramenta, para o teste conferir as tags contra o esquema (SEG-49)
	saidas   map[string]reflect.Type // o de saída, para o teste conferir as leituras do «antes» (MCP-68)

	// modulo é o módulo de IA das ferramentas que o `def` registra a seguir (PERM-35, §23.8): cada função de registro o define no
	// começo com b.em(...); uma ferramenta de outro módulo declara o dela com emModulo(...) no próprio def.
	modulo acesso.ModuloIA
}

// em define o módulo de IA das próximas ferramentas (até a próxima chamada).
func (b *builder) em(m acesso.ModuloIA) { b.modulo = m }

// declaracaoIA é o módulo e a ação de uma ferramenta no catálogo comum da IA (platform/acesso/ia_catalogo.go).
type declaracaoIA struct {
	modulo acesso.ModuloIA
	acao   string
}

// textoDeEscrita (PERM-30, §23.3) segue toda ferramenta que grava: o agente sabe que o servidor decide e que dividir o documento não adianta.
const textoDeEscrita = "Respeita as permissões, o escopo de dados e os limites de quem conectou o agente. Acima do limite, a resposta traz `aprovacao_necessaria` e o pedido de aprovação aberto; não tente contornar dividindo o documento."

func comTextoDeEscrita(d string) string {
	if strings.Contains(d, textoDeEscrita) {
		return d
	}
	return strings.TrimSpace(d) + " " + textoDeEscrita
}

// optFerramenta ajusta a declaração de uma ferramenta no `def`.
type optFerramenta func(*declaracaoIA)

// emModulo declara o módulo de IA de uma ferramenta que não é o do restante do arquivo.
func emModulo(m acesso.ModuloIA) optFerramenta { return func(d *declaracaoIA) { d.modulo = m } }

// exigeAcao declara a ação que o service confere («a|b», «a&b» ou «*»); vence a tabela gerada e acoesDeclaradas (veja acaoDaFerramenta).
// Ferramenta nova declara a dela aqui em vez de regerar a tabela.
func exigeAcao(a string) optFerramenta { return func(d *declaracaoIA) { d.acao = a } }

// ferramentaDoAcesso: o contador só usa as ferramentas contador_*, e elas só servem a ele (o portal é uma superfície separada: CT-01).
func ferramentaDoAcesso(ctx context.Context, nome string) bool {
	return (authctx.Atual(ctx).Tipo == "contador") == strings.HasPrefix(nome, "contador_")
}

// def registra uma ferramenta nos dois canais. h recebe um contexto que já carrega o principal.
func def[In, Out any](b *builder, t *mcp.Tool, h func(ctx context.Context, in In) (Out, error), opts ...optFerramenta) {
	if b.nomes[t.Name] {
		panic(fmt.Sprintf("ferramenta MCP duplicada: %s", t.Name))
	}
	if b.nomes == nil {
		b.nomes = map[string]bool{}
	}
	b.nomes[t.Name] = true
	if t.Annotations == nil || !t.Annotations.ReadOnlyHint {
		t.Description = comTextoDeEscrita(t.Description)
	}
	decl := declaracaoIA{modulo: b.modulo}
	for _, o := range opts {
		o(&decl)
	}
	decl.acao = acaoDaFerramenta(t.Name, decl.acao)
	// uma só marca da ferramenta em execução, para o MCP e para o Assistente: o motor liga cada decisão do service a ela (acesso.FerramentaDe)
	hSemMarca := h
	h = func(ctx context.Context, in In) (Out, error) {
		if authctx.Atual(ctx).Canal == acesso.CanalMCP {
			if err := acesso.ExigirCanalMCP(ctx); err != nil {
				var zero Out
				return zero, err
			}
		}
		if err := acesso.ExigirFerramentaIA(ctx, acesso.IATipoFerramenta, t.Name); err != nil {
			acesso.AnotarRecusaIA(ctx, acesso.IATipoFerramenta, t.Name, err)
			var zero Out
			return zero, err
		}
		if (t.Annotations == nil || !t.Annotations.ReadOnlyHint) && b.ia != nil && acesso.PerfilIADe(ctx) != nil {
			var zero Out
			raw, e := json.Marshal(in)
			if e != nil {
				return zero, e
			}
			if e = b.ia.ConferirEscritaIA(ctx, t.Name, raw); e != nil {
				return zero, e
			}
		}
		ctx = acesso.MoldarParaIA(ctx)
		out, err := hSemMarca(acesso.ComFerramenta(ctx, t.Name), in)
		return acesso.Moldar(ctx, out), err // PERM-17: o mesmo moldador da API, antes de o resultado chegar ao agente ou ao modelo
	}
	acesso.RegistrarIA(acesso.EntradaIA{Tipo: acesso.IATipoFerramenta, Nome: t.Name, Modulo: decl.modulo, Acao: decl.acao})
	if b.entradas == nil {
		b.entradas = map[string]reflect.Type{}
	}
	b.entradas[t.Name] = reflect.TypeFor[In]()
	if b.saidas == nil {
		b.saidas = map[string]reflect.Type{}
	}
	b.saidas[t.Name] = reflect.TypeFor[Out]()
	in, err := esquemaDe[In]()
	if err != nil {
		panic(fmt.Sprintf("schema de entrada de %s: %v", t.Name, err))
	}
	out, err := jsonschema.For[Out](schemaOpts)
	if err != nil {
		panic(fmt.Sprintf("schema de saída de %s: %v", t.Name, err))
	}
	raw, _ := json.Marshal(in) // o assistente do ERP usa só as ferramentas de leitura, com o schema original
	grava := t.Annotations == nil || !t.Annotations.ReadOnlyHint
	var validar func(json.RawMessage) error
	// A saída de uma escrita também descreve o pedido pendente, e por isso é um objeto: a que devolve lista vai em «items», senão a
	// validação da saída recusaria, depois de gravar, a chamada que roda na hora (classe em «liberar»). TEST-31c.
	emItens := false
	if grava && b.aprov != nil && !isentasDeAprovacao[t.Name] {
		if emItens = reflect.TypeFor[Out]().Kind() == reflect.Slice; emItens {
			out = &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"items": out}, Required: []string{"items"}}
		}
		if in, out, validar, err = preparaEscrita(in, out); err != nil {
			panic(fmt.Sprintf("schema de escrita de %s: %v", t.Name, err))
		}
		if extra := validacaoExtra[t.Name]; extra != nil {
			base := validar
			validar = func(raw json.RawMessage) error {
				if err := base(raw); err != nil {
					return err
				}
				return extra(raw)
			}
		}
		if campo := campoDoID(t.Name); in.Properties[campo] != nil {
			validar = recusaIDAntesDaFila(campo, validar) // ROB-144, MCP-70
		}
		if catalogoEscritas[t.Name].ExigeAprovacao {
			validar = recusaIDsAntesDoPedido(in, validar) // MCP-71
		}
		b.escritas[t.Name] = escritaMCP{Escrita: escritaDe(t.Name), validar: validar, risco: riscoPorArgs[t.Name], permissao: permissaoPorArgs[t.Name], entrada: in}
	}
	t.InputSchema, t.OutputSchema = in, out
	if grava && !moduloSemLoja(decl.modulo) {
		if b.porLoja == nil {
			b.porLoja = map[string]bool{}
		}
		b.porLoja[t.Name] = true
	}
	executar := func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		ctx, err := principal(ctx, req)
		if err != nil {
			return nil, zero, err
		}
		if !ferramentaDoAcesso(ctx, t.Name) {
			return nil, zero, errors.New("esta ferramenta não está disponível para este acesso")
		}
		// Chave ou OAuth só de leitura não grava, nem nas escritas que não exigem permissão nenhuma (ex.: registrar_sugestao_integracao):
		// as demais já falham pela permissão, que o escopo recorta.
		if pc := authctx.Atual(ctx); grava && (pc.Tipo == "chave_api" || pc.Tipo == "oauth") && !temEscopoDeEscrita(ctx) {
			return nil, zero, erro(ctx, apperr.Forbidden("Sem permissão para gravar: o acesso só tem o escopo mcp:read (falta mcp:write)."))
		}
		if grava && b.guarda != nil {
			if err := b.guarda(ctx); err != nil {
				return nil, zero, erro(ctx, err)
			}
		}
		r, err := h(ctx, args)
		if err != nil {
			return nil, zero, erro(ctx, err)
		}
		return nil, r, nil
	}
	if emItens {
		mcp.AddTool(b.s, t, func(ctx context.Context, req *mcp.CallToolRequest, args In) (*mcp.CallToolResult, any, error) {
			_, r, err := executar(ctx, req, args)
			if err != nil {
				return nil, nil, err
			}
			return nil, map[string]any{"items": r}, nil
		})
	} else {
		mcp.AddTool(b.s, t, executar)
	}
	readOnly := t.Annotations != nil && t.Annotations.ReadOnlyHint
	b.defs = append(b.defs, ai.ToolDef{Tool: ai.Tool{Name: t.Name, Description: t.Description, Schema: raw}, ReadOnly: readOnly,
		Run: func(ctx context.Context, args json.RawMessage) (any, error) {
			var v In
			if len(args) > 0 && string(args) != "null" {
				if err := json.Unmarshal(args, &v); err != nil {
					return nil, fmt.Errorf("argumentos inválidos: %v", err)
				}
			}
			r, err := h(ctx, v)
			if err != nil {
				return nil, erroDeFerramenta(ctx, err)
			}
			return r, nil
		}})
}

type BuscarIn struct {
	Busca      string `json:"busca,omitempty" jsonschema:"nome, fantasia, CPF/CNPJ, telefone ou e-mail"`
	Pagina     int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	Ativo      string `json:"ativo,omitempty" jsonschema:"true: apenas ativos; false: apenas inativos"`
	Cidade     string `json:"cidade,omitempty" jsonschema:"cidade, como cadastrada (sem UF)"`
	UF         string `json:"uf,omitempty" jsonschema:"sigla do estado, ex.: SP"`
	EtiquetaID string `json:"etiqueta_id,omitempty" jsonschema:"id (uuid) da etiqueta para filtrar clientes"`

	VendaSituacao string `json:"venda_situacao,omitempty" jsonschema:"apenas clientes: liberado, em_espera ou bloqueado (situação para vender, considerando o retorno pela data de liberação)"`
	SemCompraDias int    `json:"sem_compra_dias,omitempty" jsonschema:"apenas clientes: quem já comprou e não compra há este número de dias (exige vendas.vendas.ver); cada linha traz a última compra e o saldo vencido"`
}

// ListarFuncionariosIn: a busca comum mais os filtros próprios da lista de funcionários.
type ListarFuncionariosIn struct {
	BuscarIn
	Bairro  string `json:"bairro,omitempty" jsonschema:"bairro do endereço (parte do nome)"`
	GrupoID string `json:"grupo_id,omitempty" jsonschema:"id (uuid) do grupo de acesso"`
}

// SituacaoVendaIn é a entrada de definir_situacao_venda_cliente (CAD-04).
type SituacaoVendaIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do cliente"`
	cadastros.SituacaoVendaInput
}

type BuscarOut struct {
	Total  int                      `json:"total"`
	Pagina int                      `json:"pagina"`
	Itens  []cadastros.PessoaResumo `json:"itens"`
}

// HistoricoValoresIn: o id do item e, opcionalmente, o recorte (as mudanças mais recentes de cada série).
type HistoricoValoresIn struct {
	ID     string `json:"id" jsonschema:"id (uuid) do cadastro"`
	Limite int    `json:"limite,omitempty" jsonschema:"máximo de alterações por série (padrão 200, até 1000)"`
	Desde  string `json:"desde,omitempty" jsonschema:"apenas alterações a partir desta data (AAAA-MM-DD)"`
}

type IDIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do cadastro"`
}

// VerClienteIn é o IDIn do cliente, que aceita o mesmo «sem_pedido» do HTTP.
type VerClienteIn struct {
	ID        string `json:"id" jsonschema:"id (uuid) do cadastro"`
	SemPedido string `json:"sem_pedido,omitempty" jsonschema:"id do pedido em edição, que fica fora do crédito utilizado"`
}

type AtualizarIn struct {
	ID     string                 `json:"id" jsonschema:"id (uuid) do cadastro"`
	Campos cadastros.PessoaEdicao `json:"campos" jsonschema:"dados completos do cadastro; use ver_ primeiro e envie todos os campos, alterando apenas o necessário"`
}

type FuncOut struct {
	Total int                           `json:"total"`
	Itens []cadastros.FuncionarioResumo `json:"itens"`
}

type BuscarItensIn struct {
	Busca            string `json:"busca,omitempty" jsonschema:"nome, código interno, código de barras ou NCM"`
	Pagina           int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
	Ativo            string `json:"ativo,omitempty" jsonschema:"true: apenas ativos; false: apenas inativos"`
	GrupoID          string `json:"grupo_id,omitempty" jsonschema:"id (uuid) do grupo de produtos ou «sem» para produtos sem grupo"`
	LojaID           string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja: mostra o estoque dessa loja"`
	SituacaoEstoque  string `json:"situacao_estoque,omitempty" jsonschema:"abaixo_minimo, zerado, negativo, acima_maximo, com_estoque, sem_estoque (<= 0), minimo_alcancado ou maximo_alcancado"`
	ComVariacoes     bool   `json:"com_variacoes,omitempty" jsonschema:"quando true, inclui as variações de cada produto com variações (preço, estoque, mínimo e foto)"`
	IncluirSubgrupos bool   `json:"incluir_subgrupos,omitempty" jsonschema:"com grupo_id: inclui os produtos dos subgrupos em todos os níveis"`
	// os mesmos filtros das listas da tela (estoque-54)
	Localizacao  string            `json:"localizacao,omitempty" jsonschema:"trecho da localização no estoque (produtos; apenas com a chave Localização de estoque ativada)"`
	CamposExtras map[string]string `json:"campos_extras,omitempty" jsonschema:"filtro por campos extras, como Marca e Modelo: id do campo → valor (contém; sim/não aceita sim ou nao)"`
	ValorDe      string            `json:"valor_de,omitempty" jsonschema:"serviços: valor de venda a partir de, ex.: 10,50"`
	ValorAte     string            `json:"valor_ate,omitempty" jsonschema:"serviços: valor de venda até"`
}

// camposExtras leva o mapa do agente ao texto JSON que o filtro das listas lê.
func (in BuscarItensIn) camposExtras() string {
	if len(in.CamposExtras) == 0 {
		return ""
	}
	b, _ := json.Marshal(in.CamposExtras)
	return string(b)
}

// recusarValorDeVenda recusa valor_de e valor_ate onde a lista é de produtos: ela não filtra pelo valor de venda, e ignorar o
// argumento devolveria tudo.
func (in BuscarItensIn) recusarValorDeVenda() error {
	f := apperr.Fields{}
	for campo, v := range map[string]string{"valor_de": in.ValorDe, "valor_ate": in.ValorAte} {
		if strings.TrimSpace(v) != "" {
			f.Add(campo, "O filtro por valor de venda só existe nos serviços (buscar_servicos).")
		}
	}
	return f.Err()
}

// filtro leva os argumentos do agente ao filtro das listas, um só para as buscas de itens, para nenhum filtro se perder no caminho.
func (in BuscarItensIn) filtro() itens.Filtro {
	return itens.Filtro{Q: in.Busca, Page: max(in.Pagina, 1), Ativo: in.Ativo, GrupoID: in.GrupoID, LojaID: in.LojaID, SituacaoEstoque: in.SituacaoEstoque,
		Localizacao: in.Localizacao, CamposExtras: in.camposExtras(), ValorDe: in.ValorDe, ValorAte: in.ValorAte, ComVariacoes: in.ComVariacoes,
		IncluirSubgrupos: in.IncluirSubgrupos}
}

type BuscarItensOut struct {
	Total  int                `json:"total"`
	Pagina int                `json:"pagina"`
	Itens  []itens.ItemResumo `json:"itens"`
}

type AtualizarItemIn struct {
	ID     string           `json:"id" jsonschema:"id (uuid) do item"`
	Campos itens.ItemEdicao `json:"campos" jsonschema:"dados completos do item; use ver_ primeiro e envie todos os campos, alterando apenas o necessário"`
}

type AuxOut struct {
	Lojas    []itens.LojaItem     `json:"lojas"`
	Unidades []itens.Unidade      `json:"unidades"`
	Grupos   []itens.GrupoProduto `json:"grupos"`
	Tabelas  []itens.TabelaPreco  `json:"tabelas_preco"`
}

type PrecoResolvidoIn struct {
	ItemID     string `json:"item_id" jsonschema:"produto ou variação"`
	ClienteID  string `json:"cliente_id,omitempty" jsonschema:"cliente (regras feitas para ele)"`
	Quantidade string `json:"quantidade,omitempty" jsonschema:"padrão 1"`
	TabelaID   string `json:"tabela_id,omitempty" jsonschema:"id (uuid) da tabela de preço; vazio: a do cliente ou a padrão"`
	LojaID     string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio: a da chave"`
	Data       string `json:"data,omitempty" jsonschema:"AAAA-MM-DD; padrão hoje"`
}

type ListarPromocoesIn struct {
	Q        string `json:"q,omitempty" jsonschema:"busca pelo nome da promoção"`
	Situacao string `json:"situacao,omitempty" jsonschema:"vigente, agendada, encerrada ou inativa"`
	Tipo     string `json:"tipo,omitempty" jsonschema:"percentual, preco_fixo, leve_n_pague_m ou combo"`
	LojaID   string `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja; vazio: todas"`
	Pagina   int    `json:"pagina,omitempty" jsonschema:"página (começa em 1)"`
}

type SimularCupomIn struct {
	CupomCodigo string                `json:"cupom_codigo,omitempty" jsonschema:"código do cupom; vazio: apenas as promoções"`
	LojaID      string                `json:"loja_id,omitempty" jsonschema:"padrão: a loja do usuário conectado"`
	ClienteID   string                `json:"cliente_id,omitempty" jsonschema:"id (uuid) do cliente, quando houver regras para ele"`
	Data        string                `json:"data,omitempty" jsonschema:"AAAA-MM-DD; padrão hoje"`
	Itens       []itens.SimularItemIn `json:"itens" maxItems:"1000" jsonschema:"linhas do pedido: item_id e quantidade na unidade base (sem valor_unit, é aplicado o preço da tabela; para linha em embalagem, informe embalagem_id)"`
}

type RegrasPrecoOut struct {
	Regras []itens.RegraPreco `json:"regras"`
}

type NCMOut struct {
	Itens []consultas.NCM `json:"itens"`
}

type CFOPBuscaIn struct {
	Busca      string `json:"busca,omitempty" jsonschema:"começo do código ou palavras da descrição"`
	Direcao    string `json:"direcao,omitempty" jsonschema:"entrada (1, 2, 3) ou saida (5, 6, 7)"`
	Transporte bool   `json:"transporte,omitempty" jsonschema:"apenas os CFOP de prestação de transporte"`
	NFe        bool   `json:"nfe,omitempty" jsonschema:"apenas os que podem ser usados em NF-e"`
	Limite     int    `json:"limite,omitempty" jsonschema:"quantos devolver (padrão 20, máximo 100)"`
}

type CFOPBuscaOut struct {
	Itens []tabelas.CFOP `json:"itens"`
}

type CESTBuscaIn struct {
	NCM    string `json:"ncm,omitempty" jsonschema:"NCM do produto, inteiro ou só o começo"`
	Busca  string `json:"busca,omitempty" jsonschema:"começo do código ou palavras da descrição"`
	Limite int    `json:"limite,omitempty" jsonschema:"quantos devolver (padrão 20, máximo 100)"`
}

type CESTBuscaOut struct {
	Itens []tabelas.CEST `json:"itens"`
}

type MunicipiosOut struct {
	Itens []ibge.Municipio `json:"itens"`
}

type MunicipiosIn struct {
	UF     string `json:"uf,omitempty" jsonschema:"sigla do estado (ex.: BA)"`
	Busca  string `json:"busca,omitempty" jsonschema:"parte do nome do município, sem acento nem caixa"`
	Limite int    `json:"limite,omitempty" jsonschema:"quantos devolver (padrão 20, máximo 200)"`
}

type NCMIn struct {
	Busca string `json:"busca" jsonschema:"código (início) ou parte da descrição do NCM"`
}

type CNPJIn struct {
	CNPJ string `json:"cnpj" jsonschema:"CNPJ com ou sem pontuação"`
}

// Build cria o servidor MCP e devolve também as ferramentas para o assistente interno.
func Build(d Deps) (*mcp.Server, []ai.ToolDef) {
	b := construir(d)
	return b.s, b.defs
}

// construir registra todas as ferramentas e devolve o builder inteiro.
func construir(d Deps) *builder {
	b := &builder{s: mcp.NewServer(&mcp.Implementation{Name: "nitrous-erp", Title: "Nitrous ERP", Version: "0.1.0"},
		&mcp.ServerOptions{Instructions: "ERP para comércio e varejo. Use as tools de busca antes de criar para evitar duplicados. Documentos (CPF/CNPJ) podem ser enviados com ou sem pontuação."})}
	b.ia = d.IA
	b.s.AddReceivingMiddleware(listarPerfilIA)
	if d.IAM != nil {
		b.guarda = d.IAM.ChecarLojaAtual
	}
	if d.Guarda != nil {
		b.guarda = d.Guarda
	}
	b.escritas = map[string]escritaMCP{}
	if d.AprovacaoMCP != nil {
		b.aprov = d.AprovacaoMCP
	}
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "meu_perfil_ia", Description: "Mostra os módulos e a retenção do perfil de IA atual.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (acesso.PerfilIA, error) {
		if f := acesso.PerfilIADe(ctx); f != nil {
			return *f, nil
		}
		return acesso.PerfilIA{Modulos: []string{"*"}}, nil
	}, emModulo(acesso.IANucleo), exigeAcao("*"))
	def(b, &mcp.Tool{Name: "obter_config_gerais", Description: "Mostra as regras gerais da empresa: registros por página, bloqueio de documento repetido e casas decimais de quantidades e valores. Não exige permissão própria de leitura; não salva nada.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (cadastros.ConfigGerais, error) {
		return d.Cadastros.ObterConfigGerais(ctx)
	}, exigeAcao(acesso.AcaoSemPermissao)) // «não exige permissão própria de leitura»

	if d.Marketing != nil {
		registrarMarketing(b, d.Marketing)
	}
	if d.Planos != nil {
		b.em(acesso.IASistema)
		def(b, &mcp.Tool{Name: "ver_plano_da_empresa", Description: "Mostra o plano da empresa, o fim do período de teste, se está em modo somente consulta (teste vencido) e o uso dos limites de usuários e lojas. Não salva nada.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (planos.PlanoEmpresa, error) { return d.Planos.Estado(ctx) })
	}
	if d.Fidelidade != nil {
		registrarFidelidade(b, d.Fidelidade)
	}
	if d.Links != nil {
		registrarLinksPublicos(b, d.Links)
	}
	if d.Avisos != nil {
		b.em(acesso.IASistema)
		def(b, &mcp.Tool{Name: "ler_avisos_email", Description: "Mostra a configuração dos avisos por e-mail da empresa (quais avisos estão ativados, antecedência em dias e destinatários). Exige config.avisos; não salva nada.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, _ struct{}) (avisos.ConfigAvisos, error) { return d.Avisos.Ler(ctx) })
		def(b, &mcp.Tool{Name: "salvar_avisos_email", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}, Description: "Ativa ou desativa os avisos por e-mail (contas a pagar e a receber vencendo, estoque abaixo do mínimo, certificado A1 vencendo), com antecedência em dias e destinatários (ids de usuários; consulte os possíveis em ler_avisos_email)."}, func(ctx context.Context, in avisos.EntradaAvisos) (avisos.ConfigAvisos, error) {
			return d.Avisos.Salvar(ctx, in)
		})
	}
	b.em(acesso.IACadastros)
	for _, papel := range cadastros.Papeis {
		papel := papel
		plural := papel.Plural()
		def(b, &mcp.Tool{Name: "buscar_" + plural, Description: "Busca " + plural + " por nome, documento, telefone, e-mail ou cidade. Usa os registros por página configurados na empresa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, in BuscarIn) (BuscarOut, error) {
				if in.Pagina <= 0 {
					in.Pagina = 1
				}
				itens, total, err := d.Cadastros.Listar(ctx, papel, cadastros.Filtro{Q: in.Busca, Page: in.Pagina, PerPage: 0, Ativo: in.Ativo, Cidade: in.Cidade, UF: in.UF, EtiquetaID: in.EtiquetaID, VendaSituacao: in.VendaSituacao, SemCompraDias: in.SemCompraDias, Compras: in.SemCompraDias > 0})
				return BuscarOut{Total: total, Pagina: in.Pagina, Itens: itens}, err
			})
		ver := &mcp.Tool{Name: "ver_" + string(papel), Description: "Mostra todos os dados de um " + string(papel) + ": documentos, endereços, contatos e campos extras. Cliente: situação financeira (novo, em dia, a vencer, atrasado), limite de crédito, valor já utilizado e total comprado em 12 meses. Cliente de rede (matriz e filiais): o campo rede informa o limite compartilhado e o valor já utilizado pela rede; matriz_id vincula a filial à matriz.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
		obter := func(ctx context.Context, idTexto, semPedido string) (cadastros.Pessoa, error) {
			id, err := uuid.Parse(idTexto)
			if err != nil {
				return cadastros.Pessoa{}, apperr.InvalidMsg("id inválido")
			}
			var pedido *uuid.UUID
			if semPedido != "" {
				p, err := uid(semPedido, "sem_pedido")
				if err != nil {
					return cadastros.Pessoa{}, err
				}
				pedido = &p
			}
			return d.Cadastros.ObterSemPedido(ctx, papel, id, pedido)
		}
		if papel == cadastros.Cliente {
			def(b, ver, func(ctx context.Context, in VerClienteIn) (cadastros.Pessoa, error) {
				return obter(ctx, in.ID, in.SemPedido)
			})
		} else {
			def(b, ver, func(ctx context.Context, in IDIn) (cadastros.Pessoa, error) { return obter(ctx, in.ID, "") })
		}
		def(b, &mcp.Tool{Name: "criar_" + string(papel), Description: "Cadastra um novo " + string(papel) + ". tipo_pessoa: PF, PJ ou EX. Para PJ, nome é o nome fantasia. Requer chave com escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
			func(ctx context.Context, in cadastros.PessoaInput) (cadastros.Pessoa, error) {
				return d.Cadastros.Criar(ctx, papel, in)
			})
		def(b, &mcp.Tool{Name: "atualizar_" + string(papel), Description: "Atualiza um " + string(papel) + " existente. Envie o cadastro completo (consulte com ver_" + string(papel) + " antes). Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
			func(ctx context.Context, in AtualizarIn) (cadastros.Pessoa, error) {
				id, err := uidDeRegistro(in.ID)
				if err != nil {
					return cadastros.Pessoa{}, err
				}
				return d.Cadastros.Atualizar(ctx, papel, id, in.Campos)
			})
	}

	addCadastrosAux(b, d)
	addAcoesEmMassa(b, d)
	addCadastrosPessoas(b, d)
	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "definir_situacao_venda_cliente", Description: "Define se o cliente está liberado, em espera (apenas avisa na venda) ou bloqueado (impede gerar venda; o orçamento continua permitido), com o motivo e, opcionalmente, a data em que volta automaticamente a liberado (AAAA-MM-DD, posterior a hoje). Registra no histórico do cliente. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
		func(ctx context.Context, in SituacaoVendaIn) (cadastros.Pessoa, error) {
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return cadastros.Pessoa{}, apperr.InvalidMsg("id inválido")
			}
			return d.Cadastros.DefinirSituacaoVenda(ctx, id, in.SituacaoVendaInput)
		})
	addCadastroMescla(b, d)
	addCarteiraRegioes(b, d) // CRM-G02
	addCadastroPrivacidade(b, d)

	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "listar_funcionarios", Description: "Lista funcionários (vendedores, gerentes) com e-mail, telefone, grupo de acesso, bairro, campos extras e se têm acesso ao sistema.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarFuncionariosIn) (FuncOut, error) {
			if in.Pagina <= 0 {
				in.Pagina = 1
			}
			itens, total, err := d.Cadastros.ListarFuncionarios(ctx, cadastros.Filtro{Q: in.Busca, Page: in.Pagina, PerPage: 50, Ativo: in.Ativo, Bairro: in.Bairro, GrupoID: in.GrupoID}, "", "")
			return FuncOut{Total: total, Itens: itens}, err
		})

	if d.Itens != nil {
		b.em(acesso.IAItens)
		for _, tipo := range []itens.Tipo{itens.Produto, itens.Servico} {
			tipo := tipo
			plural := map[itens.Tipo]string{itens.Produto: "produtos", itens.Servico: "servicos"}[tipo]
			def(b, &mcp.Tool{Name: "buscar_" + plural, Description: "Busca " + strings.Replace(plural, "servico", "serviço", 1) + " por nome, código, código de barras ou NCM, com preço e estoque (saldo, reservado e disponível = saldo − reservado; a reserva existe apenas nas lojas que a ativaram). Usa os registros por página configurados na empresa.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
				func(ctx context.Context, in BuscarItensIn) (BuscarItensOut, error) {
					if in.Pagina <= 0 {
						in.Pagina = 1
					}
					if tipo == itens.Produto {
						if err := in.recusarValorDeVenda(); err != nil {
							return BuscarItensOut{}, err
						}
					}
					l, total, err := d.Itens.Listar(ctx, tipo, in.filtro())
					return BuscarItensOut{Total: total, Pagina: in.Pagina, Itens: l}, err
				})
			def(b, &mcp.Tool{Name: "ver_" + string(tipo), Description: "Mostra todos os dados de um " + string(tipo) + ": preços por tabela, estoque por loja (com o disponível depois das reservas), fiscal, fornecedores e variações.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
				func(ctx context.Context, in IDIn) (itens.Item, error) {
					id, err := uuid.Parse(in.ID)
					if err != nil {
						return itens.Item{}, apperr.InvalidMsg("id inválido")
					}
					return d.Itens.Obter(ctx, tipo, id)
				})
			def(b, &mcp.Tool{Name: "historico_valores_" + string(tipo), Description: "IT-01: evolução do preço de cada tabela de preço e do custo (cadastro e por loja) de um " + strings.Replace(string(tipo), "servico", "serviço", 1) + ", com o responsável e a origem (cadastro, ajuste em massa, importação, compra, reavaliação…). O custo só é retornado com a permissão relatorios.custos.ver. É a versão completa de «ver_" + string(tipo) + "» para o histórico: o ver_ continua devolvendo apenas o cadastro atual.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
				func(ctx context.Context, in HistoricoValoresIn) (itens.HistoricoValores, error) {
					id, err := uid(in.ID, "id")
					if err != nil {
						return itens.HistoricoValores{}, err
					}
					return d.Itens.HistoricoValores(ctx, tipo, id, itens.FiltroHistoricoValores{Limite: in.Limite, Desde: in.Desde})
				})
			def(b, &mcp.Tool{Name: "criar_" + string(tipo), Description: "Cadastra um novo " + string(tipo) + ". Informe pelo menos nome e lojas (pegue os ids em opcoes_de_itens). Preço: informe custo e, em precos, o valor ou a margem por tabela. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
				func(ctx context.Context, in itens.ItemInput) (itens.Item, error) {
					return d.Itens.Criar(ctx, tipo, in)
				})
			def(b, &mcp.Tool{Name: "atualizar_" + string(tipo), Description: "Atualiza um " + string(tipo) + " existente. Envie o item completo (consulte com ver_" + string(tipo) + " antes). Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), IdempotentHint: true}},
				func(ctx context.Context, in AtualizarItemIn) (itens.Item, error) {
					id, err := uidDeRegistro(in.ID)
					if err != nil {
						return itens.Item{}, err
					}
					return d.Itens.Atualizar(ctx, tipo, id, in.Campos)
				})
			conferirAntesDoPedido(b, "atualizar_"+string(tipo), func(ctx context.Context, in AtualizarItemIn) error {
				return itens.RecusarCustoItem(acesso.MoldarParaIA(ctx), in.Campos.ItemInput)
			})
		}
		def(b, &mcp.Tool{Name: "opcoes_de_itens", Description: "Lista lojas, unidades, grupos de produtos e tabelas de preço (com as lojas de cada uma). Use para preencher unidade_id, grupo_id e precos ao criar produtos.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, _ struct{}) (AuxOut, error) {
				var out AuxOut
				var err error
				if out.Lojas, err = d.Itens.ListarLojas(ctx); err != nil {
					return out, err
				}
				if out.Unidades, err = d.Itens.ListarUnidades(ctx); err != nil {
					return out, err
				}
				if out.Grupos, err = d.Itens.ListarGrupos(ctx, ""); err != nil {
					return out, err
				}
				out.Tabelas, err = d.Itens.ListarTabelas(ctx)
				return out, err
			})
		def(b, &mcp.Tool{Name: "preco_resolvido", Description: "OE-24: o preço que o item teria para o cliente e a quantidade, já com as regras da tabela de preço (vigência, quantidade mínima; vence a regra mais específica: item, variação, categoria, marca, geral). Devolve valor, preço base, regra aplicada e o texto de origem (ex.: «Tabela Atacado · a partir de 12 un»). tabela_id vazio: a tabela padrão e as de uso por regras; data vazia = hoje em Brasília. Somente leitura: não altera pedidos.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, in PrecoResolvidoIn) (itens.PrecoResolvido, error) {
				return d.Itens.ResolverPreco(ctx, in.ItemID, in.ClienteID, in.Quantidade, in.TabelaID, in.LojaID, in.Data)
			})
		def(b, &mcp.Tool{Name: "regras_de_preco", Description: "OE-24: as regras de preço de uma tabela (alcance, quantidade mínima, vigência, prioridade, preço fixo ou ajuste em %).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, in IDIn) (RegrasPrecoOut, error) {
				id, err := uuid.Parse(in.ID)
				if err != nil {
					return RegrasPrecoOut{}, apperr.InvalidMsg("id inválido")
				}
				l, err := d.Itens.ListarRegrasPreco(ctx, id)
				return RegrasPrecoOut{Regras: l}, err
			})
		def(b, &mcp.Tool{Name: "listar_promocoes", Description: "OE-22: promoções que aplicam o preço no pedido (percentual, preço fixo, leve N pague M, combo), com vigência, lojas, alvos e prioridade. Não são as promoções de e-mail. Somente leitura.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, in ListarPromocoesIn) (httpapi.Page[itens.Promocao], error) {
				fl := itens.FiltroPromocoes{Situacao: in.Situacao, Tipo: in.Tipo, LojaID: in.LojaID}
				fl.Q, fl.Page = in.Q, in.Pagina
				return d.Itens.ListarPromocoes(ctx, fl)
			}, emModulo(acesso.IAMarketing))
		def(b, &mcp.Tool{Name: "simular_cupom", Description: "OE-22: valor de um pedido com as promoções vigentes e o cupom informado (preço da tabela → promoção de maior prioridade → cupom), com o desconto de cada linha, o total e, se o cupom não for válido, o motivo. É o mesmo cálculo do pedido. Somente leitura: não salva nem consome uso do cupom.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, in SimularCupomIn) (itens.SimularOut, error) {
				arg := itens.SimularIn{CupomCodigo: in.CupomCodigo, Data: in.Data, Itens: in.Itens}
				for _, p := range []struct {
					campo, txt string
					dst        **uuid.UUID
				}{{"loja_id", in.LojaID, &arg.LojaID}, {"cliente_id", in.ClienteID, &arg.ClienteID}} { // ordem fixa: o erro é sempre o do primeiro campo errado (ROB-78)
					if strings.TrimSpace(p.txt) == "" {
						continue
					}
					u, err := uuid.Parse(strings.TrimSpace(p.txt))
					if err != nil {
						return itens.SimularOut{}, apperr.Invalid(map[string]string{p.campo: "Id inválido."})
					}
					*p.dst = &u
				}
				return d.Itens.Simular(ctx, arg)
			}, emModulo(acesso.IAMarketing))
		addEmbalagens(b, d)
		addItensAux(b, d)
		addAlternativos(b, d)
		addPrecosFornecedor(b, d)
		addReajuste(b, d)
		addTagsItem(b, d)
		addItensParidade(b, d) // MCP-56
	}

	if d.Numeracao != nil {
		b.em(acesso.IASistema)
		def(b, &mcp.Tool{Name: "obter_numeracoes", Description: "Mostra o último número usado e o próximo de cada registro (clientes, fornecedores, transportadoras, funcionários, orçamentos, vendas, cotações, compras, ajustes, transferências e lançamentos financeiros) e o modo em que as lojas compartilham a numeração (loja, unico ou cnpj). Documentos valem para a loja da chave.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, _ struct{}) (numeracao.NumeracaoGeral, error) {
				return d.Numeracao.Obter(ctx)
			})
	}
	if d.Estoque != nil {
		addEstoque(b, d)
		addEstoqueAux(b, d)      // MCP-03
		addEstoqueCotacoes(b, d) // MCP-46
	}
	if d.Vendas != nil {
		addVendas(b, d)
		addVendasAux(b, d) // MCP-04
		addModelosPedido(b, d)
		addVendasParidade(b, d) // MCP-57
	}
	if d.Financeiro != nil {
		addCartoes(b, d)
		addFinanceiro(b, d)
		addFinanceiroAux(b, d)   // MCP-05
		addFinanceiroFixas(b, d) // MCP-05
	}
	if d.Fiscal != nil {
		addFiscal(b, d)
		addNotasCompras(b, d) // MCP-63
		addRegrasNCM(b, d)    // nota-55
		addNotasFiscais(b, d) // MCP-64
	}
	addFiscalAux(b, d) // MCP-06 (cada parte confere o próprio service)
	if d.NotasServico != nil {
		addNFSe(b, d)
	}
	if d.Pacote != nil {
		addPacote(b, d)
	}
	if d.Contabilidade != nil {
		addContabilidade(b, d)
	}
	if d.Relatorios != nil {
		addRelatorios(b, d)
	}
	if d.Onboarding != nil {
		addOnboarding(b, d)
		if d.DadosExemplo != nil {
			addDadosExemplo(b, d)
		}
	}
	if d.Painel != nil {
		addPainel(b, d)
		addMetas(b, d)
	}
	if d.Liberacao != nil {
		addServicosDoPlano(b, d)
	}
	if d.IAM != nil {
		addLojas(b, d)
		addGrupoEconomico(b, d)
		addSessoes(b, d)
		addLimites(b, d)
		addCampos(b, d)
		addAcessoSimulador(b, d)
	}
	if d.Equipes != nil {
		addEquipes(b, d)
	}
	if d.Eventos != nil {
		addEventos(b, d)
	}
	if d.Cobranca != nil {
		addCobranca(b, d)
	}
	if d.Portal != nil {
		addPortal(b, d)
	}
	if d.Satisfacao != nil {
		addSatisfacao(b, d)
	}
	if d.Estoque != nil {
		addLoteRastreio(b, d)
	}
	if d.Webhooks != nil {
		addWebhooks(b, d)
	}
	if d.Telegram != nil {
		addTelegram(b, d)
	}
	if d.Mensageria != nil {
		addMensageria(b, d)
		addWhatsAppOficial(b, d)
		addConversas(b, d)
	}
	if d.Canais != nil {
		addCanais(b, d)
		addCanaisParidade(b, d) // MCP-58
	}
	if d.Integracoes != nil {
		addMercadoPago(b, d)
		addIntegracoes(b, d)
	}
	if d.Frete != nil {
		addFrete(b, d)
	}
	addConfiguracao(b, d)
	if d.Condicoes != nil {
		addCondicoes(b, d)
	}
	if d.Entregas != nil {
		addEntregas(b, d)
	}
	if d.Flex != nil {
		addFlex(b, d)
	}
	if d.Aprovacao != nil {
		addAprovacoes(b, d)
	}
	if d.AprovacaoMCP != nil {
		addPedidosAprovacao(b, d)
	}
	if d.EntradaXML != nil {
		addEntradaXML(b, d)
	}
	if d.Comunicados != nil {
		addComunicados(b, d)
	}
	if d.Notificacoes != nil {
		addNotificacoes(b, d)
	}
	if d.IA != nil {
		addIA(b, d)
	}
	if d.Registros != nil {
		addRegistros(b, d)
	}
	if d.Seguranca != nil {
		addSeguranca(b, d)
	}
	if d.Migracao != nil {
		addMigracao(b, d)
	}
	if d.Prospeccao != nil {
		addProspeccao(b, d)
	}
	if d.Rotas != nil {
		addRotas(b, d)
		addRotasFase3(b, d)
		addCRMCampo(b, d)
		addCadencias(b, d)
	}
	if d.Agenda != nil {
		addAgenda(b, d)
	}
	if d.Conversa != nil {
		addLerPedido(b, d) // CRM-G07
	}
	if d.Obrigacoes != nil {
		addObrigacoes(b, d)
	}
	if d.Concorrentes != nil {
		addConcorrentes(b, d)
	}
	if d.Busca != nil {
		registrarBuscaGeral(b, d.Busca)
	}
	if d.Catalogo != nil {
		addCatalogo(b, d)
	}

	b.em(acesso.IAFiscal)
	def(b, &mcp.Tool{Name: "consultar_ncm", Description: "Busca códigos NCM pelo número ou pela descrição (ex.: 'xampu', '2202'). Útil para preencher o fiscal do produto.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in NCMIn) (NCMOut, error) {
			l, err := d.Consultas.NCM(ctx, in.Busca)
			return NCMOut{Itens: l}, err
		})

	b.em(acesso.IAFiscal)
	def(b, &mcp.Tool{Name: "consultar_cfop", Description: "Busca CFOP pelo início do código ou pela descrição na tabela oficial do Portal da NF-e. 'direcao' entrada ou saida; 'transporte' apenas os de prestação de transporte.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in CFOPBuscaIn) (CFOPBuscaOut, error) {
			return CFOPBuscaOut{Itens: d.Consultas.CFOP(in.Busca, tabelas.FiltroCFOP{Direcao: in.Direcao, Transporte: in.Transporte, NFe: in.NFe}, in.Limite)}, nil
		})
	def(b, &mcp.Tool{Name: "consultar_cest", Description: "Lista os códigos CEST (Convênio ICMS 142/18) com a descrição. Com o NCM do produto e sem termo, os vinculados ao NCM; com termo, a tabela completa, os do NCM primeiro.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in CESTBuscaIn) (CESTBuscaOut, error) {
			l, err := d.Consultas.CEST(in.NCM, in.Busca, in.Limite)
			return CESTBuscaOut{Itens: l}, err
		})

	b.em(acesso.IACadastros)
	def(b, &mcp.Tool{Name: "consultar_municipio", Description: "Busca municípios do IBGE pelo nome (com a UF, apenas os do estado) e devolve o código IBGE de 7 dígitos (cMun) usado no endereço e na NF-e. Tabela embutida: não depende de internet.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in MunicipiosIn) (MunicipiosOut, error) {
			return MunicipiosOut{Itens: d.Consultas.Municipios(in.UF, in.Busca, in.Limite)}, nil
		})

	def(b, &mcp.Tool{Name: "consultar_cnpj", Description: "Consulta dados públicos de um CNPJ (razão social, nome fantasia, endereço). Útil antes de criar um cliente ou fornecedor PJ.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in CNPJIn) (consultas.Empresa, error) {
			return d.Consultas.CNPJ(ctx, in.CNPJ)
		})
	addConsultasParidade(b, d) // MCP-60
	registrarFuncionarioIP(b, d)
	registrarMensalidade(b, d)
	if d.IAM != nil {
		b.s.AddReceivingMiddleware(b.anotarLoja(d.IAM.ListarLojas)) // antes da aprovação, para ficar por dentro dela
	}
	if b.aprov != nil {
		b.s.AddReceivingMiddleware(b.interceptar(b.aprov))
		b.aprov.Registrar(b, b.listaEscritas())
	}
	return b
}

// destrutiva é a anotação das ferramentas que cancelam, estornam, desfazem ou apagam: o cliente MCP avisa antes de executar.
var destrutiva = &mcp.ToolAnnotations{DestructiveHint: num.Ptr(true)}
