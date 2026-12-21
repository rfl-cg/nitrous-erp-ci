package acessolog

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// Ativa só grava atos dos módulos ligados explicitamente. Em emergência o principal
// perde os modos para ignorar a política, mas continua sujeito à trilha.
func Ativa(ctx context.Context, modulo string) bool {
	p := authctx.Atual(ctx)
	return p.EmergenciaID != uuid.Nil || acesso.ModoEm(p.AcessoModos, modulo) == acesso.ModoAtivo
}

func Ver(ctx context.Context, modulo, dominio string, id uuid.UUID) {
	if Ativa(ctx, modulo) {
		Enfileirar(ctx, EventoAcesso{Tipo: EventoVer, Dominio: dominio, EntidadeID: id})
	}
}

func ListaSensivel(ctx context.Context, modulo, dominio string, n int, busca string) {
	if n > 50 && Ativa(ctx, modulo) {
		Enfileirar(ctx, EventoAcesso{Tipo: EventoListar, Dominio: dominio, Quantidade: Quantidade(n), Filtros: map[string]string{"q": busca}})
	}
}

// Arquivo é para consultas que montam o arquivo fora de transação. Antes de entregar,
// exige o commit da trilha com a quantidade real de linhas.
func Arquivo(ctx context.Context, d *db.DB, modulo, dominio, formato string, n int) error {
	if !Ativa(ctx, modulo) {
		return nil
	}
	tipo := EventoExportar
	if formato == "pdf" {
		tipo = EventoImprimir
	}
	return d.Tx(ctx, func(tx pgx.Tx) error {
		return Registrar(ctx, tx, EventoAcesso{Tipo: tipo, Dominio: dominio, Quantidade: Quantidade(n)})
	})
}
