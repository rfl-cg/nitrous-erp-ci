package notas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

// AlvosLink é o LINK-01 do DANFE pelo link direto: vê quem vê a nota; gera e cancela quem pode enviá-la por e-mail, na loja dela.
func (s *Service) AlvosLink() []linkpublico.Alvo {
	alvo := func(nome string, modelo int, caminho, rotulo string) linkpublico.Alvo {
		return linkpublico.Alvo{Nome: nome, Caminho: caminho, Rotulo: rotulo, Tipo: linkpublico.Nota,
			Conferir: func(ctx context.Context, tx pgx.Tx, id, _ uuid.UUID, escrita bool) (linkpublico.Conferido, error) {
				exige := "fiscal.notas.ver"
				if escrita {
					exige = PermEnviarEmail
				}
				if err := perms.Require(ctx, exige); err != nil {
					return linkpublico.Conferido{}, err
				}
				if _, err := s.lerNota(ctx, tx, id, modelo); err != nil {
					return linkpublico.Conferido{}, err
				}
				return linkpublico.Conferido{ID: id, Entidade: "nota_fiscal", EntidadeID: id, URL: s.linkDanfe}, nil
			}}
	}
	return []linkpublico.Alvo{alvo("nfe", NFe, "/fiscal/nfe/{id}", "DANFE da NF-e"), alvo("nfce", NFCe, "/fiscal/nfce/{id}", "DANFE da NFC-e")}
}
