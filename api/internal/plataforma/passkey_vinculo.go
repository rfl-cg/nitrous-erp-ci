package plataforma

// A passkey vale enquanto valerem as credenciais com que foi registrada. Cada linha guarda o vínculo (a senha e a ativação da
// verificação em duas etapas de então) e quem vai usá-la, listá-la ou contá-la compara com o de agora: trocar ou redefinir a senha,
// desligar ou refazer as duas etapas revoga, por qualquer caminho que tenha mudado o banco. A passkey revogada fica na lista, com o
// motivo, e só volta registrando de novo.

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// vinculo é o retrato das credenciais da pessoa. DuasEtapas zerada: verificação desligada.
type vinculo struct {
	Senha      []byte    `json:"senha"`
	DuasEtapas time.Time `json:"duas_etapas"`
}

func vinculoDe(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (v vinculo, err error) {
	var ativada *time.Time
	err = tx.QueryRow(ctx, `SELECT sha256(convert_to(u.senha_hash, 'UTF8')), f.ativada_em FROM users u
		LEFT JOIN usuario_2fa f ON f.user_id = u.id WHERE u.id = $1`, uid).Scan(&v.Senha, &ativada)
	if ativada != nil {
		v.DuasEtapas = *ativada
	}
	return v, err
}

// revisarPasskeys revoga, na própria transação, as passkeys da pessoa que ficaram para trás, e registra cada uma.
func (s *Service) revisarPasskeys(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	rows, err := tx.Query(ctx, `UPDATE plataforma_passkeys p SET revogada_em = $2,
			revogada_motivo = CASE WHEN p.vinculo_senha IS DISTINCT FROM sha256(convert_to(u.senha_hash, 'UTF8')) THEN 'senha' ELSE 'duas-etapas' END
		FROM users u LEFT JOIN usuario_2fa f ON f.user_id = u.id
		WHERE p.user_id = $1 AND u.id = p.user_id AND p.revogada_em IS NULL
			AND (p.vinculo_senha IS DISTINCT FROM sha256(convert_to(u.senha_hash, 'UTF8')) OR p.vinculo_2fa IS DISTINCT FROM f.ativada_em)
		RETURNING u.email, u.nome, p.nome, p.revogada_motivo`, uid, s.Now())
	if err != nil {
		return err
	}
	type revogada struct{ Email, Nome, Passkey, Motivo string }
	lista, err := pgx.CollectRows(rows, pgx.RowToStructByPos[revogada])
	if err != nil {
		return err
	}
	for _, r := range lista {
		motivo := "A senha foi trocada"
		if r.Motivo == "duas-etapas" {
			motivo = "A verificação em duas etapas foi desativada ou refeita"
		}
		if err := s.auditarTx(ctx, tx, Dono{UserID: uid, Email: r.Email, Nome: r.Nome},
			Acao{Nome: "passkey.revogar", AlvoTipo: "passkey", AlvoNome: r.Passkey, Motivo: motivo}); err != nil {
			return err
		}
	}
	return nil
}

// revisarAgora é o revisarPasskeys numa transação só dele: a revogação fica gravada mesmo que o que vem depois recuse.
func (s *Service) revisarAgora(ctx context.Context, uid uuid.UUID) error {
	return s.db.SysTx(ctx, func(tx pgx.Tx) error { return s.revisarPasskeys(ctx, tx, uid) })
}
