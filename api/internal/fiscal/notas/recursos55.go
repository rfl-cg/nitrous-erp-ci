package notas

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// RecursosNFe são as chaves da empresa para recursos que mudam o XML da nota. Nascem desligadas; com elas desligadas a nota
// sai como antes.
type RecursosNFe struct {
	TransporteRetencoes bool `json:"transporte_retencoes" doc:"Veículo, reboques e retenções (ICMS do transporte e tributos federais) na NF-e"`
	RegrasNCM           bool `json:"regras_ncm" doc:"Aplica as «Regras por NCM» aos produtos sem regra própria nem do grupo"`
	LocalEmbarque       bool `json:"local_embarque" doc:"«Informar local de embarque» (grupo exporta) na NF-e de saída com destino no exterior"`
}

// RecursosNFeEntrada é o que se grava. Sem `local_embarque` (aba aberta antes da atualização, ou cliente antigo da API) o valor
// gravado fica como está, em vez de a chave desligar sozinha.
type RecursosNFeEntrada struct {
	TransporteRetencoes bool  `json:"transporte_retencoes" doc:"Veículo, reboques e retenções (ICMS do transporte e tributos federais) na NF-e"`
	RegrasNCM           bool  `json:"regras_ncm" doc:"Aplica as «Regras por NCM» aos produtos sem regra própria nem do grupo"`
	LocalEmbarque       *bool `json:"local_embarque,omitempty" doc:"«Informar local de embarque» na NF-e. Se omitido, mantém o valor atual"`
}

const msgTransporteDesligado = "Veículo, reboques e retenções da NF-e estão desativados. O administrador pode ativá-los em Fiscal › Impostos e certificado › Configurações."

func recursosNFe(ctx context.Context, tx pgx.Tx) (r RecursosNFe, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT nfe_transporte_retencoes FROM tenant_config), false),
		coalesce((SELECT fiscal_regras_ncm FROM tenant_config), false), coalesce((SELECT nfe_local_embarque FROM tenant_config), false)`).
		Scan(&r.TransporteRetencoes, &r.RegrasNCM, &r.LocalEmbarque)
	return r, err
}

// RecursosNFe lê as chaves (quem vê ou monta notas precisa saber o que a tela oferece).
func (s *Service) RecursosNFe(ctx context.Context) (RecursosNFe, error) {
	var r RecursosNFe
	if err := podeVerAux(ctx); err != nil {
		return r, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		r, e = recursosNFe(ctx, tx)
		return e
	})
	return r, err
}

// SalvarRecursosNFe liga ou desliga as chaves: só o administrador, pelo navegador (nunca o MCP ou chave de API).
func (s *Service) SalvarRecursosNFe(ctx context.Context, in RecursosNFeEntrada) (RecursosNFe, error) {
	p, err := perms.ExigirAdministradorNoNavegador(ctx, "Somente o administrador, pelo navegador, pode ativar ou desativar esses recursos da nota.")
	if err != nil {
		return RecursosNFe{}, err
	}
	var out RecursosNFe
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := recursosNFe(ctx, tx)
		if err != nil {
			return err
		}
		out = RecursosNFe{TransporteRetencoes: in.TransporteRetencoes, RegrasNCM: in.RegrasNCM, LocalEmbarque: antes.LocalEmbarque}
		if in.LocalEmbarque != nil {
			out.LocalEmbarque = *in.LocalEmbarque
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_config (tenant_id, nfe_transporte_retencoes, fiscal_regras_ncm, nfe_local_embarque) VALUES (app_tenant(), $1, $2, $3)
			ON CONFLICT (tenant_id) DO UPDATE SET nfe_transporte_retencoes = EXCLUDED.nfe_transporte_retencoes, fiscal_regras_ncm = EXCLUDED.fiscal_regras_ncm,
				nfe_local_embarque = EXCLUDED.nfe_local_embarque`,
			out.TransporteRetencoes, out.RegrasNCM, out.LocalEmbarque); err != nil {
			return err
		}
		if antes == out {
			return nil
		}
		return audit.Log(ctx, tx, "empresa", p.TenantID, "recursos_nfe_alterados", map[string]any{"transporte_retencoes": out.TransporteRetencoes, "regras_ncm": out.RegrasNCM, "local_embarque": out.LocalEmbarque})
	})
	return out, err
}
