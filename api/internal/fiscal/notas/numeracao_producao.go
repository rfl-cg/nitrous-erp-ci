package notas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
)

// ONB-02: quem troca de sistema diz em que número a loja parou, e esse número é o de PRODUÇÃO, esteja a loja em qual ambiente
// estiver. A gravação da configuração inteira (SalvarConfig) só mexe no contador do ambiente em uso; este caminho grava o de
// Produção sem trocar o ambiente. O teste em homologação usa o contador do ambiente 2 e nunca toca neste.

// NumeracaoProducaoModelo é a série e o próximo número de um modelo. Campo omitido fica como está.
type NumeracaoProducaoModelo struct {
	Serie   *int   `json:"serie,omitempty" minimum:"0" maximum:"999" doc:"Série que passa a ser usada (a mesma é usada na homologação). Se omitida, mantém a atual" jsonschema:"série que passa a ser usada (vale também na homologação); omita para manter a atual"`
	Proximo *int64 `json:"proximo,omitempty" minimum:"1" maximum:"999999999" doc:"Número da próxima nota em Produção. Se omitido, o contador não é alterado" jsonschema:"número da próxima nota em Produção; omita para não alterar o contador"`
}

type NumeracaoProducaoInput struct {
	edicao.Precondicao
	NFe              *NumeracaoProducaoModelo `json:"nfe,omitempty" jsonschema:"NF-e (modelo 55)"`
	NFCe             *NumeracaoProducaoModelo `json:"nfce,omitempty" jsonschema:"NFC-e (modelo 65)"`
	ConfirmarReducao bool                     `json:"confirmar_reducao,omitempty" doc:"Obrigatório quando o próximo número é menor que o atual da série" jsonschema:"somente a pedido explícito do usuário: permite reduzir o próximo número da série (nunca abaixo do que já foi usado)"`
}

// SalvarNumeracaoProducao grava a série em uso e o próximo número de Produção da NF-e e da NFC-e da loja, sem trocar o
// ambiente. O número nunca fica abaixo do que a série já usou; baixar o que só foi digitado pede confirmação.
func (s *Service) SalvarNumeracaoProducao(ctx context.Context, lojaID uuid.UUID, in NumeracaoProducaoInput) (FiscalConfig, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.editar"); err != nil {
		return FiscalConfig{}, err
	}
	f := apperr.Fields{}
	for campo, m := range map[string]*NumeracaoProducaoModelo{"nfe": in.NFe, "nfce": in.NFCe} {
		if m == nil {
			continue
		}
		if m.Serie != nil && (*m.Serie < 0 || *m.Serie > 999) {
			f.Add(campo+".serie", "Informe uma série de 0 a 999.")
		}
		if m.Proximo != nil && (*m.Proximo < 1 || *m.Proximo > 999999999) {
			f.Add(campo+".proximo", "Informe um número de 1 a 999999999.")
		}
	}
	if err := f.Err(); err != nil {
		return FiscalConfig{}, err
	}
	loja := s.lojaAlvo(ctx, lojaID)
	var out FiscalConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, in.Versao); err != nil {
			return err
		}
		antes, err := configParaAtualizar(ctx, tx, loja)
		if err != nil {
			return err
		}
		dados := map[string]any{"loja": loja}
		for _, x := range []struct {
			campo  string
			modelo int
			serie  int
			coluna string
			m      *NumeracaoProducaoModelo
		}{
			{"nfe", NFe, antes.NFe.Serie, "nfe_serie", in.NFe},
			{"nfce", NFCe, antes.NFCe.Serie, "nfce_serie", in.NFCe},
		} {
			if x.m == nil || (x.m.Serie == nil && x.m.Proximo == nil) {
				continue
			}
			serie := x.serie
			if x.m.Serie != nil {
				serie = *x.m.Serie
			}
			if serie != x.serie {
				if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET `+x.coluna+`=$2, updated_at=now() WHERE loja_id=$1`, loja, serie); err != nil {
					return err
				}
				dados[x.coluna] = serie
			}
			if x.m.Proximo == nil {
				continue
			}
			// cria e trava a linha do contador (uma emissão ao mesmo tempo espera)
			if err := elevarUltimo(ctx, tx, loja, x.modelo, serie, 1, 0); err != nil {
				return err
			}
			atual, err := ultimoDe(ctx, tx, loja, x.modelo, serie, 1)
			if err != nil {
				return err
			}
			novo := *x.m.Proximo - 1
			if novo == atual {
				continue
			}
			if novo < atual {
				usado, err := maiorNumeroUsado(ctx, tx, loja, x.modelo, serie, 1)
				if err != nil {
					return err
				}
				if novo < usado {
					f.Add(x.campo+".proximo", fmt.Sprintf("O próximo número de Produção não pode ser menor que %d: a série %d já tem nota, inutilização ou número usado até %d.", usado+1, serie, usado))
					continue
				}
				if !in.ConfirmarReducao {
					f.Add(x.campo+".proximo", fmt.Sprintf("O próximo número de Produção da série %d é %d atualmente. Para reduzi-lo, confirme.", serie, atual+1))
					continue
				}
			}
			if err := definirUltimo(ctx, tx, loja, x.modelo, serie, 1, novo); err != nil {
				return err
			}
			dados[x.campo+"_proximo_producao"] = *x.m.Proximo
		}
		if err := f.Err(); err != nil {
			return err
		}
		if len(dados) > 1 {
			if err := audit.Log(ctx, tx, "fiscal_loja", loja, "configuracao_salva", dados); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE lojas SET updated_at=updated_at WHERE id=$1`, loja); err != nil {
				return err
			}
		}
		out, err = lerConfig(ctx, tx, loja, perms.Has(ctx, "fiscal.certificado.ver"))
		out.QRVersaoTravada = s.configEmissao().NFCeQRVersaoTravada
		s.avisarVirada(&out)
		return err
	})
	return out, err
}
