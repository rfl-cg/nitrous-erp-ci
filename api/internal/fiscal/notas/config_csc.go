package notas

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

type credencialCSC struct {
	token    *string
	csc      string
	limpar   bool
	campoCSC string
}

func sufixoAmbienteCSC(ambiente int) string {
	if ambiente == 1 {
		return "producao"
	}
	return "homologacao"
}

func (c FiscalConfig) temCSC(ambiente int) bool {
	if ambiente == 1 {
		return c.CSCDefinidoProducao
	}
	return c.CSCDefinidoHomologacao
}

func (c FiscalConfigNFCe) tokenCSC(ambiente int) string {
	token := c.IDTokenHomologacao
	if ambiente == 1 {
		token = c.IDTokenProducao
	}
	if token != nil {
		return *token
	}
	return ""
}

func (in FiscalConfigInput) credenciaisCSC(antes FiscalConfigNFCe, f apperr.Fields) map[int]credencialCSC {
	credenciais := map[int]credencialCSC{
		1: {token: in.NFCe.IDTokenProducao, csc: strings.TrimSpace(in.CSCProducao), limpar: in.LimparCSCProducao, campoCSC: "csc_producao"},
		2: {token: in.NFCe.IDTokenHomologacao, csc: strings.TrimSpace(in.CSCHomologacao), limpar: in.LimparCSCHomologacao, campoCSC: "csc_homologacao"},
	}
	for ambiente, cred := range credenciais {
		campoToken := "nfce.id_token_" + sufixoAmbienteCSC(ambiente)
		if ambiente == in.NFCe.Ambiente {
			// Uma edição legada tem prioridade sobre o campo específico devolvido sem alterações.
			editouLegado := in.NFCe.IDToken != nil && strings.TrimSpace(*in.NFCe.IDToken) != antes.tokenCSC(antes.Ambiente)
			if cred.token == nil || (editouLegado && strings.TrimSpace(*cred.token) == antes.tokenCSC(ambiente)) {
				cred.token = in.NFCe.IDToken
				campoToken = "nfce.id_token"
			}
			if cred.csc == "" && !cred.limpar && (strings.TrimSpace(in.CSC) != "" || in.LimparCSC) {
				cred.csc, cred.limpar, cred.campoCSC = strings.TrimSpace(in.CSC), in.LimparCSC, "csc"
			}
		}
		if cred.token != nil {
			token := strings.TrimSpace(*cred.token)
			if token != "" && !br.SoDigitos(token) {
				f.Add(campoToken, "O ID do token deve conter apenas números.")
			}
			cred.token = &token
		}
		if cred.csc != "" && len(cred.csc) < 16 {
			f.Add(cred.campoCSC, "O CSC tem pelo menos 16 caracteres.")
		}
		credenciais[ambiente] = cred
	}
	return credenciais
}

func (s *Service) salvarCSC(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ambiente int, cred credencialCSC) error {
	if cred.csc == "" && !cred.limpar {
		return nil
	}
	var cif []byte
	if cred.csc != "" {
		var err error
		cif, err = s.cofre.Cifrar([]byte(cred.csc), contextoSegredo(ctx, loja, "csc"))
		if err != nil {
			return apperr.Invalid(map[string]string{cred.campoCSC: "O CSC não pode ser armazenado: " + err.Error() + "."})
		}
	}
	_, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET
		nfce_csc_cifrado_homologacao = CASE WHEN $2 = 2 THEN $3 ELSE nfce_csc_cifrado_homologacao END,
		nfce_csc_cifrado_producao = CASE WHEN $2 = 1 THEN $3 ELSE nfce_csc_cifrado_producao END
		WHERE loja_id = $1`, loja, ambiente, cif)
	return err
}

// Lê o par na mesma consulta para não misturar um token anterior a uma edição com o CSC novo.
func lerCredencialCSC(ctx context.Context, tx pgx.Tx, loja uuid.UUID, ambiente int) (string, []byte, error) {
	var token string
	var cif []byte
	err := tx.QueryRow(ctx, `SELECT
		CASE WHEN $2 = 1 THEN nfce_id_token_producao ELSE nfce_id_token_homologacao END,
		CASE WHEN $2 = 1 THEN nfce_csc_cifrado_producao ELSE nfce_csc_cifrado_homologacao END
		FROM fiscal_lojas WHERE loja_id = $1`, loja, ambiente).Scan(&token, &cif)
	return token, cif, err
}
