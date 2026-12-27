// Package linkpublico é o motor único dos links públicos por token (LINK-01): guarda o hash e o token cifrado, conta a validade
// do último envio e cancela. Os módulos só dizem qual é o documento; a resolução sem login fica nas funções app_link_* do banco,
// que já recusam o link vencido ou cancelado.
package linkpublico

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// TipoLink é o que o link abre; é também a chave da validade configurável.
type TipoLink string

const (
	Pedido   TipoLink = "pedido"
	Nota     TipoLink = "nota"
	Cotacao  TipoLink = "cotacao"
	Pacote   TipoLink = "pacote"   // o pacote do contador guarda o link nas próprias colunas; aqui só a validade
	Promocao TipoLink = "promocao" // mídia das promoções: link assinado; aqui a validade e o cancelamento por campanha
	NFSe     TipoLink = "nfse"     // DANFSe: a nota não tem coluna de token (só a cifra na linha do link); o prazo é o do DANFE
)

// validade é o tipo cujo prazo configurado vale para o link: DANFE e DANFSe dividem o mesmo.
func (t TipoLink) validade() string {
	if t == NFSe {
		return string(Nota)
	}
	return string(t)
}

// MsgIndisponivel é a resposta única do link que não existe, venceu ou foi cancelado (sem nada da empresa).
const MsgIndisponivel = "Este link não existe mais ou venceu. Solicite um novo à loja."

// Indisponivel é o 404 dos links públicos.
func Indisponivel() error { return &apperr.Error{Kind: apperr.KindNotFound, Msg: MsgIndisponivel} }

type alvoBanco struct {
	coluna, tabela string
	novo           func() string
}

var alvos = map[TipoLink]alvoBanco{
	Pedido:   {"pedido_id", "pedidos", token.Novo},
	Nota:     {"nota_id", "notas_fiscais", token.Novo},
	Cotacao:  {"cotacao_fornecedor_id", "cotacao_fornecedores", func() string { return token.URL(24) }},
	Promocao: {coluna: "campanha_id"},
	NFSe:     {coluna: "nota_servico_id", novo: token.Novo},
}

// Motor grava e lê os links. O valor nil não abre nem cifra (os serviços sem link público não precisam dele).
type Motor struct{ cofre *segredo.Cofre }

// Novo cria o motor com o cofre que cifra os tokens.
func Novo(cofre *segredo.Cofre) *Motor { return &Motor{cofre: cofre} }

func contexto(tenant, linha uuid.UUID) string {
	return "link_publico:" + tenant.String() + ":" + linha.String()
}

func init() {
	segredo.Registrar(segredo.Entrada{Tabela: "links_publicos", Coluna: "token_cifrado", PK: []string{"id"}, Extras: []string{"tenant_id"},
		Contexto: func(l segredo.Linha) string { return contexto(uuid.MustParse(l["tenant_id"]), uuid.MustParse(l["id"])) }})
}

func (m *Motor) cifrar(ctx context.Context, linha uuid.UUID, tok string) ([]byte, bool) {
	if m == nil || m.cofre == nil {
		return nil, false
	}
	b, err := m.cofre.Cifrar([]byte(tok), contexto(authctx.Atual(ctx).TenantID, linha))
	if err != nil {
		slog.WarnContext(ctx, "link público: não foi possível cifrar", "err", err)
		return nil, false
	}
	return b, true
}

// Abrir devolve o token cifrado da linha; vazio quando não há o que abrir.
func (m *Motor) Abrir(ctx context.Context, linha *uuid.UUID, cifrado []byte) string {
	if m == nil || m.cofre == nil || linha == nil || len(cifrado) == 0 {
		return ""
	}
	b, err := m.cofre.Decifrar(cifrado, contexto(authctx.Atual(ctx).TenantID, *linha))
	if err != nil {
		slog.WarnContext(ctx, "link público: não foi possível abrir o token", "err", err)
		return ""
	}
	return string(b)
}

// Gerar cria um token novo para o documento: o anterior para de abrir na hora e a validade recomeça.
func (m *Motor) Gerar(ctx context.Context, tx pgx.Tx, tipo TipoLink, alvo uuid.UUID) (string, error) {
	a, ok := alvos[tipo]
	if !ok || a.novo == nil {
		return "", fmt.Errorf("linkpublico: tipo sem link: %s", tipo)
	}
	tok := a.novo()
	var linha uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO links_publicos (tenant_id, `+a.coluna+`, token_hash, expira_em)
		VALUES (app_tenant(), $1, $2, now() + make_interval(days => app_link_dias(app_tenant(), $3)))
		ON CONFLICT (tenant_id, `+a.coluna+`) DO UPDATE SET token_hash = EXCLUDED.token_hash, token_cifrado = NULL, revogado_em = NULL,
			legado = false, renovado_em = now(), expira_em = EXCLUDED.expira_em
		RETURNING id`, alvo, token.HashHex(tok), tipo.validade()).Scan(&linha); err != nil {
		return "", err
	}
	return tok, m.guardar(ctx, tx, a, alvo, linha, tok)
}

// guardar cifra o token na linha e tira o texto da tabela de origem (gravar NULL grava o marcador «sem token», migration 1890).
// Sem cofre, o token fica na coluna de origem, como antes do LINK-01 (o gatilho mantém o hash).
func (m *Motor) guardar(ctx context.Context, tx pgx.Tx, a alvoBanco, alvo, linha uuid.UUID, tok string) error {
	cifrado, ok := m.cifrar(ctx, linha, tok)
	if !ok {
		if a.tabela == "" { // sem coluna de origem não há onde deixar o token: sem cofre não há link
			return apperr.InvalidMsg("Não foi possível criar o link: o cofre de segredos do servidor não está disponível.")
		}
		// x:ok sql: tabela do registro fechado de alvos; valores em $n
		_, err := tx.Exec(ctx, `UPDATE `+a.tabela+` SET token = $2 WHERE id = $1 AND token IS DISTINCT FROM $2`, alvo, tok)
		return err
	}
	// só se o link ainda é deste token: outro «gerar» no meio do caminho não recebe a cifra do anterior
	if _, err := tx.Exec(ctx, `UPDATE links_publicos SET token_cifrado = $2 WHERE id = $1 AND token_hash = $3`, linha, cifrado, token.HashHex(tok)); err != nil {
		return err
	}
	if a.tabela == "" {
		return nil
	}
	// x:ok sql: tabela do registro fechado de alvos; valores em $n
	_, err := tx.Exec(ctx, `UPDATE `+a.tabela+` SET token = NULL WHERE id = $1 AND token = $2`, alvo, tok)
	return err
}

// Estado é o link de um documento hoje.
type Estado struct {
	Token     string
	Vence     *time.Time
	Cancelado bool
	Vencido   bool
}

// ValeAte é o último dia em que o link abre (AAAA-MM-DD, horário de Brasília); vazio sem validade.
func (e Estado) ValeAte() string {
	if e.Vence == nil || e.Cancelado {
		return ""
	}
	return br.DataEm(e.Vence.Add(-time.Second))
}

// Estado lê o link do documento. O token antigo, ainda em texto, é cifrado neste primeiro uso.
func (m *Motor) Estado(ctx context.Context, tx pgx.Tx, tipo TipoLink, alvo uuid.UUID) (Estado, error) {
	a, ok := alvos[tipo]
	if !ok {
		return Estado{}, fmt.Errorf("linkpublico: tipo sem link: %s", tipo)
	}
	var (
		e       Estado
		linha   *uuid.UUID
		cifrado []byte
		antigo  string
	)
	q := `SELECT l.id, l.token_cifrado, l.revogado_em IS NOT NULL, app_link_vence(l), `
	if a.tabela != "" {
		q += `app_token_claro(t.token) FROM ` + a.tabela + ` t LEFT JOIN links_publicos l ON l.` + a.coluna + ` = t.id WHERE t.id = $1`
	} else {
		q += `'' FROM links_publicos l WHERE l.` + a.coluna + ` = $1`
	}
	var revogado *bool
	err := tx.QueryRow(ctx, q, alvo).Scan(&linha, &cifrado, &revogado, &e.Vence, &antigo)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, nil
	}
	if err != nil {
		return e, err
	}
	e.Cancelado = revogado != nil && *revogado
	e.Vencido = !e.Cancelado && e.Vence != nil && !e.Vence.After(time.Now())
	switch {
	case e.Cancelado:
	case antigo != "":
		e.Token = antigo
		if linha != nil {
			if err := m.guardar(ctx, tx, a, alvo, *linha, antigo); err != nil {
				return e, err
			}
		}
	default:
		e.Token = m.Abrir(ctx, linha, cifrado)
	}
	return e, nil
}

// Renovar é o «enviar de novo»: a validade recomeça e o link continua o mesmo. Num link cancelado, reviver (envio pedido por uma
// pessoa) cria um link novo; sem reviver (mensagem automática) devolve vazio e o documento vai sem link.
func (m *Motor) Renovar(ctx context.Context, tx pgx.Tx, tipo TipoLink, alvo uuid.UUID, reviver bool) (string, error) {
	e, err := m.Estado(ctx, tx, tipo, alvo)
	if err != nil {
		return "", err
	}
	if e.Cancelado && !reviver {
		return "", nil
	}
	if e.Token == "" {
		return m.Gerar(ctx, tx, tipo, alvo)
	}
	a := alvos[tipo]
	// greatest: enviar nunca encurta o que outro envio (o portal) já garantiu
	_, err = tx.Exec(ctx, `UPDATE links_publicos SET renovado_em = now(), legado = false,
		expira_em = greatest(expira_em, now() + make_interval(days => app_link_dias(app_tenant(), $2))) WHERE `+a.coluna+` = $1`, alvo, tipo.validade())
	return e.Token, err
}

// Estender garante que o link do documento vale ao menos até quando (o portal do cliente, ao ser enviado). Só alcança link vivo:
// cancelado continua cancelado e vencido continua vencido (um endereço antigo, repassado a outros, não volta a abrir).
func (m *Motor) Estender(ctx context.Context, tx pgx.Tx, tipo TipoLink, donos []uuid.UUID, ate time.Time) error {
	a := alvos[tipo]
	_, err := tx.Exec(ctx, `UPDATE links_publicos l SET expira_em = greatest(l.expira_em, $2)
		WHERE l.`+a.coluna+` = ANY($1) AND l.revogado_em IS NULL AND app_link_vence(l) > now()`, donos, ate)
	return err
}

// Cancelar apaga o link: página, PDF, assinatura e registro de abertura param de responder na hora.
func (m *Motor) Cancelar(ctx context.Context, tx pgx.Tx, tipo TipoLink, alvo uuid.UUID) error {
	a, ok := alvos[tipo]
	if !ok {
		return fmt.Errorf("linkpublico: tipo sem link: %s", tipo)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO links_publicos (tenant_id, `+a.coluna+`, revogado_em) VALUES (app_tenant(), $1, clock_timestamp())
		ON CONFLICT (tenant_id, `+a.coluna+`) DO UPDATE SET revogado_em = clock_timestamp(), token_hash = NULL, token_cifrado = NULL`, alvo); err != nil {
		return err
	}
	if a.tabela == "" {
		return nil
	}
	// x:ok sql: tabela do registro fechado de alvos; valores em $n
	_, err := tx.Exec(ctx, `UPDATE `+a.tabela+` SET token = NULL WHERE id = $1 AND app_token_claro(token) <> ''`, alvo)
	return err
}

// Tokens abre os links ativos de vários documentos (listas). O cancelado e o vencido não aparecem no mapa.
func (m *Motor) Tokens(ctx context.Context, tx pgx.Tx, tipo TipoLink, donos []uuid.UUID) (map[uuid.UUID]string, error) {
	a, ok := alvos[tipo]
	if !ok || a.tabela == "" {
		return nil, fmt.Errorf("linkpublico: tipo sem link: %s", tipo)
	}
	out := map[uuid.UUID]string{}
	if len(donos) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT t.id, app_token_claro(t.token), l.id, l.token_cifrado FROM `+a.tabela+` t
		JOIN links_publicos l ON l.`+a.coluna+` = t.id AND l.revogado_em IS NULL AND app_link_vence(l) > now() WHERE t.id = ANY($1)`, donos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var antigo string
		var linha *uuid.UUID
		var cifrado []byte
		if err := rows.Scan(&id, &antigo, &linha, &cifrado); err != nil {
			return nil, err
		}
		if antigo == "" {
			antigo = m.Abrir(ctx, linha, cifrado)
		}
		if antigo != "" {
			out[id] = antigo
		}
	}
	return out, rows.Err()
}

// Dias é a validade configurada (ou o padrão) do tipo, na empresa da sessão.
func Dias(ctx context.Context, tx pgx.Tx, tipo TipoLink) (int, error) {
	var d int
	err := tx.QueryRow(ctx, `SELECT app_link_dias(app_tenant(), $1)`, string(tipo)).Scan(&d)
	return d, err
}
