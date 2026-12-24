package onboarding

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// feitoPelosDados acrescenta o que os passos 10 a 13 (ONB-03) já sabem pelos dados: algum canal ligado, o segundo fator da pessoa, o
// aparelho dela com avisos e, para o convidado, a foto. O tour só vale pela marca.
func feitoPelosDados(ctx context.Context, tx pgx.Tx, user uuid.UUID, dados map[string]bool) error {
	var conectar, proteger, bolso, foto bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM msg_canais WHERE ativo) OR EXISTS (SELECT 1 FROM email_config WHERE ativo)
			OR EXISTS (SELECT 1 FROM email_transporte) OR EXISTS (SELECT 1 FROM mkt_contas WHERE situacao <> 'desconectada'),
		EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL)
			OR EXISTS (SELECT 1 FROM usuario_celular WHERE user_id = $1 AND codigo_2fa_em IS NOT NULL),
		EXISTS (SELECT 1 FROM push_assinaturas WHERE user_id = $1),
		EXISTS (SELECT 1 FROM funcionarios WHERE user_id = $1 AND foto_key IS NOT NULL)`, user).Scan(&conectar, &proteger, &bolso, &foto); err != nil {
		return err
	}
	dados["conectar"], dados["proteger"], dados["bolso"], dados["foto"] = conectar, proteger, bolso, foto
	return nil
}
