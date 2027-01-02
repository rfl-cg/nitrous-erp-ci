package cadastros

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

type ConfigGerais struct {
	edicao.Precondicao
	num.Precisao
	AtualizadoEm              time.Time `json:"atualizado_em,omitempty" required:"false" readOnly:"true"`
	RegistrosPorPagina        int       `json:"registros_por_pagina" enum:"20,30,40,50,60,70,80,90,100"`
	BloquearDocumentoRepetido bool      `json:"bloquear_documento_repetido"`
	// Só leitura: a chave é salva em Estoque › Configurações; toda tela que mostra a localização a lê daqui, sem precisar da permissão de lá.
	LocalizacaoEstoque bool `json:"localizacao_estoque,omitempty" required:"false" readOnly:"true" doc:"A opção «Localização de estoque» está ativada (salva nas configurações de estoque)"`
}

func (s *Service) ObterConfigGerais(ctx context.Context) (out ConfigGerais, err error) {
	out = ConfigGerais{RegistrosPorPagina: 20, BloquearDocumentoRepetido: true}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.Gerais.Ler(ctx, tx, &out.AtualizadoEm); err != nil {
			return err
		}
		e := tx.QueryRow(ctx, `SELECT registros_por_pagina, bloquear_documento_repetido, casas_quantidades, casas_valores FROM tenant_config`).Scan(&out.RegistrosPorPagina, &out.BloquearDocumentoRepetido, &out.Quantidades, &out.Valores)
		if e != nil && e != pgx.ErrNoRows {
			return e
		}
		out.LocalizacaoEstoque, e = LocalizacaoLigada(ctx, tx)
		return e
	})
	return
}

// LocalizacaoLigada diz se a chave «Localização de estoque» está ligada: só então a localização aparece em telas e arquivos.
func LocalizacaoLigada(ctx context.Context, tx pgx.Tx) (ligada bool, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT config->'localizacao' = 'true'::jsonb FROM estoque_config), false)`).Scan(&ligada)
	return
}
func (s *Service) SalvarConfigGerais(ctx context.Context, in ConfigGerais) (ConfigGerais, error) {
	if err := perms.Require(ctx, "config.gerais"); err != nil {
		return in, err
	}
	if in.RegistrosPorPagina < 20 || in.RegistrosPorPagina > 100 || in.RegistrosPorPagina%10 != 0 {
		return in, apperr.InvalidMsg("Escolha de 20 a 100 registros, em passos de 10.")
	}
	f := apperr.Fields{}
	if q := in.Quantidades; q != nil && (*q < 0 || *q == 1 || *q > 10) {
		f.Add("casas_quantidades", "Escolha Nenhuma ou de 2 a 10 casas decimais.")
	}
	if v := in.Valores; v != nil && (*v < 2 || *v > 10) {
		f.Add("casas_valores", "Escolha de 2 a 10 casas decimais.")
	}
	if err := f.Err(); err != nil {
		return in, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT * FROM tenant_config`)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "config_gerais", authctx.Atual(ctx).TenantID, "alterada", map[string]any{"registros_por_pagina": in.RegistrosPorPagina, "bloquear_documento_repetido": in.BloquearDocumentoRepetido})
			}
		}()
		// Uma trava por empresa serializa os saves: sem ela, um 2º save leria o valor antigo, pularia o
		// LOCK TABLE e voltaria a causar deadlock com a edição de pessoas.
		if err := edicao.Gerais.Conferir(ctx, tx, in.Versao); err != nil {
			return err
		}
		// Mudar o bloqueio trava a tabela de pessoas antes de tocar em tenant_config: o gatilho
		// das pessoas pega a linha da configuração, e a ordem inversa causaria deadlock.
		atual := true
		if e := tx.QueryRow(ctx, `SELECT bloquear_documento_repetido FROM tenant_config`).Scan(&atual); e != nil && e != pgx.ErrNoRows {
			return e
		}
		if atual != in.BloquearDocumentoRepetido {
			if _, e := tx.Exec(ctx, `LOCK TABLE pessoas IN SHARE ROW EXCLUSIVE MODE`); e != nil {
				return e
			}
		}
		e := tx.QueryRow(ctx, `INSERT INTO tenant_config(tenant_id,registros_por_pagina,bloquear_documento_repetido,casas_quantidades,casas_valores) VALUES(app_tenant(),$1,$2,$3,$4) ON CONFLICT(tenant_id) DO UPDATE SET registros_por_pagina=$1,bloquear_documento_repetido=$2,casas_quantidades=coalesce($3,tenant_config.casas_quantidades),casas_valores=coalesce($4,tenant_config.casas_valores) RETURNING casas_quantidades,casas_valores`, in.RegistrosPorPagina, in.BloquearDocumentoRepetido, in.Quantidades, in.Valores).Scan(&in.Quantidades, &in.Valores)
		if e != nil {
			return e
		}
		if in.BloquearDocumentoRepetido {
			var repetido bool
			if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pessoas WHERE documento IS NOT NULL AND deleted_at IS NULL GROUP BY papel,documento HAVING count(*)>1)`).Scan(&repetido); e != nil {
				return e
			}
			if repetido {
				return apperr.Conflict("Há CPF/CNPJ repetidos. Ajuste os cadastros antes de ativar o bloqueio.")
			}
		}
		// O índice único recusa reativar o bloqueio enquanto houver duplicados.
		_, e = tx.Exec(ctx, `UPDATE pessoas SET documento_exclusivo=$1 WHERE documento_exclusivo<>$1`, in.BloquearDocumentoRepetido)
		if e != nil {
			return e
		}
		in.Versao = nil
		return edicao.Gerais.Avancar(ctx, tx, &in.AtualizadoEm)
	})
	return in, err
}

// GarantirConfig cria, se faltar, a linha de tenant_config da empresa. O gatilho das pessoas a cria na primeira pessoa gravada;
// dentro da transação longa de uma prévia ou de um bloco da migração, a linha nova fica invisível e todo cadastro concorrente
// espera essa transação acabar. Quem grava muitas pessoas de uma vez chama isto antes, numa transação curta própria.
func (s *Service) GarantirConfig(ctx context.Context) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO tenant_config(tenant_id) VALUES (app_tenant()) ON CONFLICT DO NOTHING`)
		return err
	})
}
