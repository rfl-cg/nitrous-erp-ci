package plataforma

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/planos"
	"nitrous/api/internal/platform/apperr"
)

// SAAS-04: liga e desliga a escolha do plano no cadastro público. Nasce desligada.

const chaveCadastroPlanos = "cadastro_planos" // plataforma_config

// para as gravações de «Planos» e «Custos» que tirariam o último plano do cadastro
const msgUltimoPlanoDoCadastro = "Este é o último plano disponível no cadastro. Desative «Plano no cadastro público» antes desta alteração."

// CadastroPlanos é o estado da escolha de plano no cadastro.
type CadastroPlanos struct {
	Ligado        bool `json:"ligado"`
	PlanosProntos int  `json:"planos_prontos" doc:"Planos ativos, visíveis no cadastro e com preço mensal"`
}

type CadastroPlanosEntrada struct {
	Ligado bool   `json:"ligado"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

func lerCadastroPlanos(ctx context.Context, tx pgx.Tx) (c CadastroPlanos, err error) {
	err = tx.QueryRow(ctx, `SELECT app_cadastro_planos(),
		(SELECT count(*)::int FROM plataforma_planos WHERE ativo AND visivel_cadastro AND preco_mensal IS NOT NULL)`).Scan(&c.Ligado, &c.PlanosProntos)
	return c, err
}

// exigirPlanoNoCadastro recusa, na transação de quem chama, um estado em que a escolha de plano fica ativada sem nenhum plano
// ativo, visível e com preço. Serve à ativação e a toda gravação que tire um plano do cadastro (arquivar, ocultar, excluir,
// retirar o preço).
func exigirPlanoNoCadastro(ctx context.Context, tx pgx.Tx, mensagem string) error {
	c, err := lerCadastroPlanos(ctx, tx)
	if err == nil && c.Ligado && c.PlanosProntos == 0 {
		return apperr.Conflict(mensagem)
	}
	return err
}

// CadastroComPlanos devolve o estado da escolha de plano no cadastro.
func (s *Service) CadastroComPlanos(ctx context.Context) (c CadastroPlanos, err error) {
	if _, err := s.Dono(ctx); err != nil {
		return c, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		c, err = lerCadastroPlanos(ctx, tx)
		return err
	})
	return c, err
}

// SalvarCadastroComPlanos liga ou desliga a escolha; ligar exige ao menos um plano visível, ativo e com preço.
func (s *Service) SalvarCadastroComPlanos(ctx context.Context, in CadastroPlanosEntrada) (c CadastroPlanos, err error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return c, err
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return c, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := planos.TravarCatalogo(ctx, tx); err != nil {
			return err
		}
		antes, err := lerCadastroPlanos(ctx, tx)
		if err != nil {
			return err
		}
		valor := "0"
		if in.Ligado {
			valor = "1"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, chaveCadastroPlanos, valor); err != nil {
			return err
		}
		if err := exigirPlanoNoCadastro(ctx, tx, "Informe o preço de ao menos um plano visível no cadastro antes de ativar a escolha de plano."); err != nil {
			return err
		}
		if err := s.auditarTx(ctx, tx, d, Acao{Nome: "config.cadastro_planos", AlvoTipo: "config", AlvoNome: chaveCadastroPlanos, Motivo: in.Motivo,
			Dados: map[string]any{"antes": antes.Ligado, "depois": in.Ligado}}); err != nil {
			return err
		}
		c, err = lerCadastroPlanos(ctx, tx)
		return err
	})
	return c, err
}
