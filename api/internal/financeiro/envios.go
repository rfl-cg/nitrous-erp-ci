package financeiro

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Os envios do lançamento ficam na mesma tabela dos envios da nota fiscal (nota_envios, migration 1115):
// uma linha pertence a uma nota OU a um lançamento.

// Documentos que o Financeiro envia ao cliente por e-mail e que gravam envio: Pix, recibo e fatura (FIN-07), boleto (BOL-01) e link de pagamento.
const (
	DocEnvioRecibo = "recibo"
	DocEnvioFatura = "fatura"
	DocEnvioBoleto = "boleto"
	DocEnvioPix    = "pix"
	DocEnvioLink   = "link_pagamento"
)

type EnvioLancamento struct {
	ID        uuid.UUID `json:"id"`
	Canal     string    `json:"canal" enum:"email,link"`
	Destino   string    `json:"destino" doc:"Destinatário. Mascarado para usuários que apenas visualizam (sem editar) o lançamento" sensivel:"contato"`
	Documento string    `json:"documento" enum:"recibo,fatura,boleto,pix,link_pagamento" sensivel:"pessoal"`
	Assunto   string    `json:"assunto"`
	Status    string    `json:"status" enum:"enviado,falhou"`
	Erro      string    `json:"erro"`
	AtorNome  string    `json:"ator_nome"`
	CriadoEm  time.Time `json:"criado_em"`
}

// registrarEnvio grava no histórico do lançamento o e-mail que acabou de sair (ou que falhou). Recebe a transação de quem chama: o Pix a abre só para este registro, depois do envio, e ignora o erro (o e-mail já saiu).
func registrarEnvio(ctx context.Context, tx pgx.Tx, lancID uuid.UUID, documento, para, assunto string, erroEnvio error) error {
	status, erro := "enviado", ""
	if erroEnvio != nil {
		status, erro = "falhou", erroEnvio.Error()
		if r := []rune(erro); len(r) > 300 {
			erro = string(r[:300])
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO nota_envios (id, tenant_id, lancamento_id, canal, destino, assunto, documento, status, erro, ator_nome)
		VALUES ($1, app_tenant(), $2, 'email', $3, $4, $5, $6, $7, $8)`, uuid.New(), lancID, para, assunto, documento, status, erro, authctx.Atual(ctx).Nome)
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", lancID, "envio_"+status, map[string]any{"documento": documento, "para": para})
}

// Envios é o histórico de envios (e-mail) do lançamento, do mais novo para o mais antigo.
func (s *Service) Envios(ctx context.Context, tipo string, id uuid.UUID) ([]EnvioLancamento, error) {
	if err := exigir(ctx, tipo, "ver"); err != nil {
		return nil, err
	}
	inteiro := perms.Has(ctx, permLanc(tipo, "editar"))
	out := []EnvioLancamento{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := carregar(ctx, tx, tipo, id, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, canal, destino, documento, assunto, status, erro, ator_nome, created_at
			FROM nota_envios WHERE lancamento_id = $1 ORDER BY created_at DESC, id LIMIT 100`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e EnvioLancamento
			if err := rows.Scan(&e.ID, &e.Canal, &e.Destino, &e.Documento, &e.Assunto, &e.Status, &e.Erro, &e.AtorNome, &e.CriadoEm); err != nil {
				return err
			}
			if !inteiro && e.Canal == "email" {
				e.Destino = texto.MascararEmail(e.Destino)
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// Tetos de e-mails ao cliente pela ficha do lançamento (Pix, recibo e fatura), por hora: evitam encher a caixa de um cliente
// (ou de um endereço digitado errado) por clique repetido ou por um agente em laço.
const (
	EnviosPorLancamentoHora = 10
	EnviosPorUsuarioHora    = 60
)

// limitarEnvio conta um envio contra o teto do lançamento e do usuário (ou da chave de API) e recusa com 429 ao passar.
func (s *Service) limitarEnvio(ctx context.Context, lancID uuid.UUID) error {
	return s.limitarEnvioChaves(ctx, lancID.String(), s.enviosLanc, s.enviosUser, "Este lançamento")
}

// limitarEnvioChaves é o mesmo teto para qualquer documento enviado por e-mail: por alvo (lançamento, cadastro) e por usuário na
// empresa (ou chave de API). alvo abre a mensagem («Este cadastro já recebeu…»).
func (s *Service) limitarEnvioChaves(ctx context.Context, chave string, porAlvo, porUsuario *limite.Limitador, alvo string) error {
	p := authctx.Atual(ctx)
	quem := p.UserID.String()
	if p.UserID == uuid.Nil {
		quem = p.TenantID.String() + "/" + p.Nome
	}
	if retry, ok := porAlvo.Permitir(p.TenantID.String() + "/" + chave); !ok {
		return apperr.TooManyRequests(alvo+" já recebeu muitos e-mails na última hora. Tente novamente mais tarde.", retry)
	}
	if retry, ok := porUsuario.Permitir(quem); !ok {
		return apperr.TooManyRequests("Você enviou muitos e-mails na última hora. Tente novamente mais tarde.", retry)
	}
	return nil
}
