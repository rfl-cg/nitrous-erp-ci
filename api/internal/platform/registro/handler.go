package registro

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/observ"
)

const (
	omitida         = "[chave não prevista]"
	omitidaSensivel = "[omitido]"
	ilegivel        = "[valor ilegível]"
)

// camada é um WithAttrs ou um WithGroup, aplicados na hora de escrever para os campos do contexto ficarem sempre no topo.
type camada struct {
	grupo string
	attrs []slog.Attr
}

type handler struct {
	base    slog.Handler
	versao  string
	camadas []camada
}

// Novo envolve o handler do processo: completa cada registro com os campos do contexto, mascara todo texto com a lista
// única de dados pessoais (observ.Mascarar) e omite o valor de chave que não está na lista. Registrar nunca falha a
// operação: o que não dá para ler sai como «[valor ilegível]».
func Novo(base slog.Handler) slog.Handler { return &handler{base: base, versao: observ.Release()} }

func (h *handler) Enabled(ctx context.Context, n slog.Level) bool { return h.base.Enabled(ctx, n) }

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.mais(camada{attrs: limpar(attrs)})
}

func (h *handler) WithGroup(nome string) slog.Handler {
	if nome == "" {
		return h
	}
	return h.mais(camada{grupo: nome})
}

func (h *handler) mais(c camada) slog.Handler {
	n := *h
	n.camadas = append(slices.Clip(h.camadas), c)
	return &n
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	var attrs []slog.Attr
	codigo := ""
	r.Attrs(func(a slog.Attr) bool {
		if codigo == "" {
			codigo = codigoDe(a)
		}
		attrs = append(attrs, limparAttr(a))
		return true
	})
	for i := len(h.camadas) - 1; i >= 0; i-- {
		if c := h.camadas[i]; c.grupo != "" {
			attrs = []slog.Attr{{Key: c.grupo, Value: slog.GroupValue(attrs...)}}
		} else {
			attrs = append(slices.Clone(c.attrs), attrs...)
		}
	}
	if codigo != "" && !slices.ContainsFunc(attrs, func(a slog.Attr) bool { return a.Key == CodigoErro }) {
		attrs = append(attrs, slog.String(CodigoErro, codigo))
	}
	out := slog.NewRecord(r.Time, r.Level, texto(r.Message), r.PC)
	out.AddAttrs(completar(h.doContexto(ctx), attrs)...)
	return h.base.Handle(ctx, out)
}

// Reservados são os campos que só o contexto preenche.
var Reservados = []string{Tipo, Operacao, OperacaoOrigem, Versao, Empresa, Loja, Usuario, Agente, Canal, Aparelho}

// completar junta os campos do contexto aos da chamada. O do contexto sempre fica com o nome: o da chamada que use o nome de
// um campo reservado, ou o de um campo que o contexto preencheu com outro valor, ganha «_detalhe».
func completar(ctx, chamada []slog.Attr) []slog.Attr {
	doContexto := map[string]string{}
	for _, a := range ctx {
		doContexto[a.Key] = a.Value.String()
	}
	out := slices.Clone(ctx)
	for _, a := range chamada {
		v, ok := doContexto[a.Key]
		if ok && a.Value.String() == v {
			continue // diz o mesmo
		}
		if ok || slices.Contains(Reservados, a.Key) {
			a.Key += "_detalhe"
		}
		out = append(out, a)
	}
	return out
}

func (h *handler) doContexto(ctx context.Context) []slog.Attr {
	if ctx == nil {
		ctx = context.Background()
	}
	m := de(ctx)
	p, ok := authctx.From(ctx)
	if !ok {
		p, _ = observ.Identidade(ctx)
	}
	var out []slog.Attr
	s := func(c, v string) {
		if v != "" {
			out = append(out, slog.String(c, v))
		}
	}
	id := func(c string, v uuid.UUID) {
		if v != uuid.Nil {
			s(c, v.String())
		}
	}
	tipo := m.tipo
	if tipo == "" {
		tipo = "sistema"
	}
	s(Tipo, tipo)
	s(Area, m.area)
	s(Operacao, IDOperacao(ctx))
	s(OperacaoOrigem, m.origem)
	s(Versao, h.versao)
	id(Empresa, p.TenantID)
	id(Loja, p.LojaID)
	if p.Tipo == "" || p.Tipo == "usuario" {
		id(Usuario, p.UserID)
	} else {
		id(Agente, p.AtorID())
	}
	s(Canal, p.Canal)
	s(Aparelho, m.aparelho)
	return out
}

func limpar(attrs []slog.Attr) []slog.Attr {
	out := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		out[i] = limparAttr(a)
	}
	return out
}

func limparAttr(a slog.Attr) (out slog.Attr) {
	chave := nomeSeguro(a.Key)
	defer func() {
		if recover() != nil {
			out = slog.String(chave, ilegivel)
		}
	}()
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		return slog.Attr{Key: chave, Value: slog.GroupValue(limpar(v.Group())...)}
	}
	if a.Key != "" && !Prevista(a.Key) {
		return slog.String(chave, omitida)
	}
	switch v.Kind() {
	case slog.KindString:
		s := v.String()
		// endereço de rede é identificador técnico da investigação (limite por IP, ataque), não dado de cadastro
		if a.Key == "ip" || a.Key == "addr" {
			if _, err := netip.ParseAddr(s); err == nil || a.Key == "addr" {
				return slog.String(chave, s)
			}
		}
		return slog.String(chave, texto(s))
	case slog.KindInt64, slog.KindUint64, slog.KindFloat64:
		if !numeroTecnico[a.Key] && pareceDocumento(v.String()) {
			return slog.String(chave, "[documento]")
		}
	case slog.KindAny:
		return slog.Attr{Key: chave, Value: qualquer(v)}
	}
	return slog.Attr{Key: chave, Value: v}
}

var nomeDeChave = regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)

// nomeSeguro: a chave de um par mal formado é o próprio valor; só um nome com cara de chave é escrito.
func nomeSeguro(c string) string {
	if c == "" || Prevista(c) || (len(c) <= 30 && nomeDeChave.MatchString(c)) {
		return c
	}
	return "chave_invalida"
}

// numeroTecnico são as chaves cujo número nunca é documento nem telefone, mesmo com a mesma quantidade de dígitos.
var numeroTecnico = map[string]bool{"duracao_ms": true, "ms": true, "bytes": true, "chat": true}

// pareceDocumento diz se um número inteiro tem a forma de CPF, CNPJ ou telefone (com DDD, com ou sem o 55).
func pareceDocumento(n string) bool {
	if !br.SoDigitos(n) {
		return false
	}
	switch len(n) {
	case 11, 14:
		return true
	case 10: // fixo: DDD e número começado por 2 a 5 (um carimbo de tempo não casa)
		return n[0] != '0' && n[1] != '0' && n[2] >= '2' && n[2] <= '5'
	case 12, 13:
		return strings.HasPrefix(n, "55")
	}
	return false
}

// nomeSensivel: em estrutura, mapa ou JSON, o valor destes nomes nunca é escrito.
var nomeSensivel = regexp.MustCompile(`(?i)senha|password|token|secret|segredo|authorization|cookie|api_?key|private|cpf|cnpj|documento|e_?mail|telefone|celular|whatsapp|endereco|certificado|pfx|csc|nome`)

// parSensivel acha o mesmo nome com valor em texto dentro de um JSON embutido numa mensagem (ex.: a resposta de um provedor).
var parSensivel = regexp.MustCompile(`(?i)("[a-z0-9_\-]*(?:senha|password|token|secret|segredo|authorization|cookie|api_?key)[a-z0-9_\-]*"\s*:\s*)"(?:[^"\\]|\\.)*"`)

// qualquer mascara erros, listas e estruturas; o valor só é trocado quando a máscara muda alguma coisa.
func qualquer(v slog.Value) slog.Value {
	switch x := v.Any().(type) {
	case nil:
		return v
	case uuid.UUID, *uuid.UUID, []uuid.UUID:
		return v
	case error:
		return slog.StringValue(texto(x.Error()))
	case []byte: // em base64 a máscara não lê
		if utf8.Valid(x) {
			return slog.StringValue(texto(string(x)))
		}
		return slog.StringValue(fmt.Sprintf("[%d bytes]", len(x)))
	}
	bruto, err := json.Marshal(v.Any())
	if err != nil {
		return slog.StringValue(texto(fmt.Sprintf("%+v", v.Any())))
	}
	dec := json.NewDecoder(bytes.NewReader(bruto))
	dec.UseNumber()
	var arvore any
	if err := dec.Decode(&arvore); err != nil {
		return slog.StringValue(ilegivel)
	}
	if limpa, mudou := mascararArvore(arvore); mudou {
		return slog.AnyValue(limpa)
	}
	return v
}

// contagemDeTokens: «tokens_entrada» e afins são números de uso da IA, não a credencial.
func contagemDeTokens(nome string, v any) bool {
	_, numero := v.(json.Number)
	return numero && strings.Contains(strings.ToLower(nome), "tokens")
}

func mascararArvore(v any) (any, bool) {
	mudou := false
	switch t := v.(type) {
	case string:
		s := texto(t)
		return s, s != t
	case json.Number:
		if pareceDocumento(t.String()) {
			return "[documento]", true
		}
	case []any:
		for i, x := range t {
			n, m := mascararArvore(x)
			t[i], mudou = n, mudou || m
		}
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			chave := texto(k)
			mudou = mudou || chave != k
			if nomeSensivel.MatchString(k) && x != nil && !contagemDeTokens(k, x) {
				out[chave], mudou = omitidaSensivel, true
				continue
			}
			n, m := mascararArvore(x)
			out[chave], mudou = n, mudou || m
		}
		return out, mudou
	}
	return v, mudou
}

// texto mascara um texto livre; um UUID sozinho é identificador técnico e fica.
func texto(s string) string {
	if len(s) == 36 && uuid.Validate(s) == nil {
		return s
	}
	s = strings.ReplaceAll(s, `\u0026`, "&") // o «&» escapado do JSON esconde parte do e-mail
	s = parSensivel.ReplaceAllString(s, `${1}"`+omitidaSensivel+`"`)
	return observ.Mascarar(s)
}

// codigoDe tira do erro o código que ajuda a investigar: o SQLSTATE do banco ou o código do problema.
func codigoDe(a slog.Attr) (codigo string) {
	defer func() {
		if recover() != nil {
			codigo = ""
		}
	}()
	err, ok := a.Value.Any().(error)
	if !ok || err == nil {
		return ""
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return ""
}
