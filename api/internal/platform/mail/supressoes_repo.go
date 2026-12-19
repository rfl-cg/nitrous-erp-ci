package mail

import (
	"context"
	"crypto/sha256"

	"github.com/jackc/pgx/v5"
)

type supressao struct {
	hash   [sha256.Size]byte
	motivo string
}

func (s *Supressoes) motivoSupressao(ctx context.Context, hash [sha256.Size]byte, aviso bool) (string, error) {
	var motivo string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(
			(SELECT motivo FROM email_supressoes WHERE destinatario_hash = $1 AND ($2 OR motivo <> 'unsubscribed')), '')`,
			hash[:], aviso).Scan(&motivo)
	})
	return motivo, err
}

func (s *Supressoes) gravar(ctx context.Context, supressoes []supressao) error {
	if len(supressoes) == 0 {
		return nil
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var lote pgx.Batch
		for _, sup := range supressoes {
			lote.Queue(`INSERT INTO email_supressoes (destinatario_hash, motivo)
				VALUES ($1, $2) ON CONFLICT (destinatario_hash) DO UPDATE SET motivo = EXCLUDED.motivo
				WHERE email_supressoes.motivo = 'unsubscribed' AND EXCLUDED.motivo <> 'unsubscribed'`, sup.hash[:], sup.motivo)
		}
		return tx.SendBatch(ctx, &lote).Close()
	})
}

// SupressoesMarketing consulta em lote a lista da plataforma, que também vale
// para promoções. O chamador fornece apenas endereços do público da empresa.
func (s *Supressoes) SupressoesMarketing(ctx context.Context, emails []string) (map[string]bool, error) {
	bloqueados := make(map[string]bool)
	if len(emails) == 0 {
		return bloqueados, nil
	}
	hashes := make([][]byte, 0, len(emails))
	enderecos := make(map[[sha256.Size]byte]string, len(emails))
	for _, email := range emails {
		hash := hashEndereco(email)
		hashes = append(hashes, hash[:])
		enderecos[hash] = email
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT destinatario_hash FROM email_supressoes WHERE destinatario_hash = ANY($1::bytea[])`, hashes)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var hash []byte
			if err := rows.Scan(&hash); err != nil {
				return err
			}
			bloqueados[enderecos[[sha256.Size]byte(hash)]] = true
		}
		return rows.Err()
	})
	return bloqueados, err
}
