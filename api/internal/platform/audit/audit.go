// Package audit grava o histórico de alterações (aba "Eventos" das fichas).
package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/registro"
)

type Evento struct {
	ID       uuid.UUID       `json:"id"`
	Acao     string          `json:"acao"`
	AtorTipo string          `json:"ator_tipo"`
	AtorNome string          `json:"ator_nome"`
	Canal    string          `json:"canal"`
	Dados    json.RawMessage `json:"dados,omitempty"`
	CriadoEm time.Time       `json:"criado_em"`
}

// Log grava o registro na mesma transação da alteração e, quando (entidade, ação) corresponde a um tipo do catálogo,
// publica o evento de sistema (platform/eventos) também nela.
func Log(ctx context.Context, tx pgx.Tx, entidade string, id uuid.UUID, acao string, dados any) error {
	var raw []byte
	if dados != nil {
		raw, _ = json.Marshal(dados)
	}
	sql, args := comando(ctx, entidade, id, acao, raw)
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		return err
	}
	// A trilha encadeia a referência à mudança, sem copiar dados pessoais.
	switch entidade {
	case "grupo_acesso", "usuario_acesso", "politica_campos", "sessoes_politicas", "limites", "escopos_registro", "acoes_confirmacao":
		if acessolog.Ativa(ctx, "config") {
			if err := acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoPolitica, Dominio: entidade, EntidadeID: id, Motivo: acessolog.Codigo(acao, "alterada")}); err != nil {
				return err
			}
		}
	case "aprovacao":
		if (acao == "aprovada" || acao == "rejeitada") && acessolog.Ativa(ctx, "aprovacoes") {
			tipo := acessolog.EventoAprovado
			if acao == "rejeitada" {
				tipo = acessolog.EventoRejeitado
			}
			if err := acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: tipo, Dominio: entidade, EntidadeID: id}); err != nil {
				return err
			}
		}
	}
	return eventos.DeAuditoria(ctx, tx, entidade, id, acao, raw)
}

// Comando devolve o INSERT do registro de auditoria e os argumentos, para quem grava em lote (pgx.Batch) em vez de chamar Log.
// Não publica evento de sistema: as gravações em lote (migração de dados) não geram enxurrada de eventos.
func Comando(ctx context.Context, entidade string, id uuid.UUID, acao string, dados any) (string, []any) {
	var raw []byte
	if dados != nil {
		raw, _ = json.Marshal(dados)
	}
	return comando(ctx, entidade, id, acao, raw)
}

func comando(ctx context.Context, entidade string, id uuid.UUID, acao string, raw []byte) (string, []any) {
	p := authctx.Atual(ctx)
	canal := p.Canal
	if canal == "" {
		canal = "api"
	}
	return `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, ator_id, ator_nome, canal, dados, ip, loja_id, via_delegacao, operacao_id)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13, ''))`,
		[]any{uuid.Must(uuid.NewV7()), entidade, id, acao, p.Tipo, p.AtorDaTrilha(), p.Nome, canal, raw, ipValido(authctx.IP(ctx)), lojaAuditoria(p.LojaID), num.UUIDOuNil(p.Delegacao.Usada()), registro.IDOperacao(ctx)}
}

// LogSys grava o registro fora de qualquer empresa (login, logout, renovação da sessão), como nitrous_sys: a empresa vem do
// principal, não de app_tenant(). Não publica evento de sistema. Só IP, loja e quem agiu: nunca senha, e-mail ou token.
func LogSys(ctx context.Context, tx pgx.Tx, p authctx.Principal, entidade string, id uuid.UUID, acao string) error {
	return LogSysDados(ctx, tx, p, entidade, id, acao, nil)
}

// LogSysDados é o LogSys com detalhes (ex.: o motivo de um acesso de suporte, CD-17). Nunca senha, token ou dado pessoal de cliente.
func LogSysDados(ctx context.Context, tx pgx.Tx, p authctx.Principal, entidade string, id uuid.UUID, acao string, dados any) error {
	var raw []byte
	if dados != nil {
		raw, _ = json.Marshal(dados)
	}
	canal := p.Canal
	if canal == "" {
		canal = "api"
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, ator_id, ator_nome, canal, dados, ip, loja_id, operacao_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13, ''))`,
		uuid.Must(uuid.NewV7()), p.TenantID, entidade, id, acao, p.Tipo, p.AtorDaTrilha(), p.Nome, canal, raw, ipValido(authctx.IP(ctx)), lojaAuditoria(p.LojaID), registro.IDOperacao(ctx))
	return err
}

// ipValido devolve o IP sem zona (fe80::1%eth0) ou vazio quando não é um endereço: a coluna só aceita inet.
func ipValido(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	return a.WithZone("").String()
}

func List(ctx context.Context, tx pgx.Tx, entidade string, id uuid.UUID) ([]Evento, error) {
	rows, err := tx.Query(ctx, `SELECT id, acao, ator_tipo, coalesce(ator_nome,''), canal, dados, created_at
		FROM audit_log WHERE entidade = $1 AND entidade_id = $2 ORDER BY created_at DESC LIMIT 201`, entidade, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Evento, error) {
		var e Evento
		err := r.Scan(&e.ID, &e.Acao, &e.AtorTipo, &e.AtorNome, &e.Canal, &e.Dados, &e.CriadoEm)
		return e, err
	})
	for i := range out {
		if err != nil {
			return nil, err
		}
		out[i].Dados, err = acesso.FiltrarJSON(authctx.Atual(ctx).Campos, out[i].Dados)
	}
	return db.TetoLista(ctx, "auditoria-"+entidade, out, 200), err
}

func lojaAuditoria(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// SemCampos tira dos dados dos eventos, em qualquer nível, as chaves com estes nomes: o histórico não conta a quem não vê um campo
// (PERM-17) o valor que a tela esconde. A lista de eventos continua a mesma (quem, quando e o que foi feito).
func SemCampos(evs []Evento, nomes []string) []Evento {
	if len(nomes) == 0 {
		return evs
	}
	fora := make(map[string]bool, len(nomes))
	for _, n := range nomes {
		fora[n] = true
	}
	var limpar func(v any)
	limpar = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				if fora[k] {
					delete(t, k)
					continue
				}
				limpar(x)
			}
		case []any:
			for _, x := range t {
				limpar(x)
			}
		}
	}
	out := slices.Clone(evs)
	for i := range out {
		var d any
		dec := json.NewDecoder(bytes.NewReader(out[i].Dados))
		dec.UseNumber()
		if len(out[i].Dados) == 0 || dec.Decode(&d) != nil {
			continue
		}
		limpar(d)
		if raw, err := json.Marshal(d); err == nil {
			out[i].Dados = raw
		}
	}
	return out
}
