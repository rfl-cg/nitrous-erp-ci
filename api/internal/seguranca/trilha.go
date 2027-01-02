package seguranca

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// PERM-27: a trilha de acesso (permissoes-v2.md §20) vista por quem audita (config.seguranca) e por quem quer ver o próprio histórico.
// O service é um só para a tela e o MCP; a lógica da trilha mora em platform/acessolog.

// FiltroTrilhaIn é o filtro da lista do auditor (datas de Brasília, AAAA-MM-DD; Ate é inclusivo).
type FiltroTrilhaIn struct {
	De, Ate    string
	Evento     string
	UsuarioID  uuid.UUID
	Dominio    string
	Canal      string
	Emergencia bool
	Page       int
	PerPage    int
}

// periodo converte as datas de Brasília em instantes [de, ate). Vazio = sem limite daquele lado.
func periodo(de, ate string) (*time.Time, *time.Time, error) {
	var d, a *time.Time
	if de != "" {
		t, ok := br.DataISOEm(de, br.Fuso)
		if !ok {
			return nil, nil, apperr.InvalidMsg("Informe a data inicial como AAAA-MM-DD.")
		}
		d = &t
	}
	if ate != "" {
		t, ok := br.DataISOEm(ate, br.Fuso)
		if !ok {
			return nil, nil, apperr.InvalidMsg("Informe a data final como AAAA-MM-DD.")
		}
		t = t.AddDate(0, 0, 1)
		a = &t
	}
	return d, a, nil
}

// ListarTrilha é a tela de auditoria: a trilha da empresa, mais recente primeiro.
func (s *Service) ListarTrilha(ctx context.Context, in FiltroTrilhaIn) (acessolog.PaginaTrilha, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return acessolog.PaginaTrilha{}, err
	}
	de, ate, err := periodo(in.De, in.Ate)
	if err != nil {
		return acessolog.PaginaTrilha{}, err
	}
	var out acessolog.PaginaTrilha
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		out, e = acessolog.Listar(ctx, tx, acessolog.FiltroTrilha{De: de, Ate: ate, Evento: in.Evento, UsuarioID: in.UsuarioID, Dominio: in.Dominio,
			Canal: in.Canal, Emergencia: in.Emergencia, Page: in.Page, PerPage: in.PerPage})
		return e
	})
	return out, err
}

// MeuHistoricoAcesso é o que a própria pessoa fez nos domínios sensíveis (o titular pode pedir, §20.5). O filtro é a pessoa do principal
// (ou a que conectou o agente): nunca um id vindo da entrada.
func (s *Service) MeuHistoricoAcesso(ctx context.Context, deStr, ateStr string, page, perPage int) (acessolog.PaginaTrilha, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.TenantID == uuid.Nil || p.DonoID() == uuid.Nil {
		return acessolog.PaginaTrilha{}, apperr.Unauthorized("Sessão não encontrada.")
	}
	de, ate, err := periodo(deStr, ateStr)
	if err != nil {
		return acessolog.PaginaTrilha{}, err
	}
	var out acessolog.PaginaTrilha
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		out, e = acessolog.MeuHistorico(ctx, tx, p.DonoID(), de, ate, page, perPage)
		return e
	})
	return out, err
}

// VerificarTrilha recalcula a cadeia da empresa no período (padrão: os últimos 30 dias) e diz «íntegro» ou o primeiro elo quebrado.
func (s *Service) VerificarTrilha(ctx context.Context, deStr, ateStr string) (acessolog.IntegridadeTrilha, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return acessolog.IntegridadeTrilha{}, err
	}
	de, ate, err := periodo(deStr, ateStr)
	if err != nil {
		return acessolog.IntegridadeTrilha{}, err
	}
	agora := time.Now()
	if ate == nil {
		ate = &agora
	}
	if de == nil {
		t := ate.AddDate(0, 0, -30)
		de = &t
	}
	var out acessolog.IntegridadeTrilha
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		out, e = acessolog.Verificar(ctx, tx, *de, *ate)
		return e
	})
	return out, err
}

// LerConfigTrilha devolve a retenção da trilha da empresa.
func (s *Service) LerConfigTrilha(ctx context.Context) (acessolog.ConfigTrilha, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return acessolog.ConfigTrilha{}, err
	}
	var out acessolog.ConfigTrilha
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { out, e = acessolog.LerConfig(ctx, tx); return e })
	return out, err
}

// SalvarConfigTrilha grava a retenção (6 a 60 meses) e deixa o rastro no log de auditoria da empresa. O expurgo só roda se a plataforma o ligar.
func (s *Service) SalvarConfigTrilha(ctx context.Context, meses int) (acessolog.ConfigTrilha, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return acessolog.ConfigTrilha{}, err
	}
	p := authctx.Atual(ctx)
	var out acessolog.ConfigTrilha
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		antes, e := acessolog.LerConfig(ctx, tx)
		if e != nil {
			return e
		}
		if out, e = acessolog.SalvarConfig(ctx, tx, meses, p.DonoID()); e != nil {
			return e
		}
		if antes.RetencaoMeses != meses { // salvar o mesmo prazo não é uma alteração (REG-06A)
			if e = audit.Log(ctx, tx, "trilha_acesso", p.TenantID, "retencao_alterada", map[string]any{"meses": audit.Mudanca{De: antes.RetencaoMeses, Para: meses}}); e != nil {
				return e
			}
		}
		return acessolog.Registrar(ctx, tx, acessolog.EventoAcesso{Tipo: acessolog.EventoPolitica, Dominio: "seguranca.trilha", Motivo: "retencao_alterada", Quantidade: acessolog.Quantidade(meses)})
	})
	return out, err
}
