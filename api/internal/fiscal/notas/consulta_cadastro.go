package notas

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

type ConsultaCadastroFiscalInput struct {
	UF     string    `json:"uf" minLength:"2" maxLength:"2" doc:"UF do endereço principal do cliente"`
	CNPJ   string    `json:"cnpj,omitempty" maxLength:"18" doc:"CNPJ do cliente. Tem prioridade sobre a IE."`
	IE     string    `json:"ie,omitempty" maxLength:"24" doc:"Inscrição estadual, usada quando o cliente ainda não tem CNPJ no formulário."`
	LojaID uuid.UUID `json:"loja_id,omitempty" doc:"Loja do certificado A1. Padrão: loja ativa."`
}

type SugestaoCadastroFiscal struct {
	IE          string `json:"ie"`
	Situacao    string `json:"situacao"`
	IndicadorIE *int   `json:"indicador_ie,omitempty" enum:"1,2,9" doc:"Sugestão de indIEDest, quando a situação permitir"`
}

type ConsultaCadastroFiscal struct {
	CStat     int                      `json:"cstat"`
	Simulado  bool                     `json:"simulado"`
	Sugestoes []SugestaoCadastroFiscal `json:"sugestoes"`
	// DiagnosticoExclusivo (X-41, RV 163/164 da NT 2026.007): só informativo, nunca bloqueia nada.
	DiagnosticoExclusivo string `json:"diagnostico_exclusivo,omitempty" readOnly:"true" doc:"Leitura da consulta para a NF-e sem IE (rejeições 163 e 164); só diagnóstico"`
}

// diagnosticoExclusivoCCC lê o retorno do CCC pela ótica das rejeições 163 (CNPJ com IE normal ou rural ativa na UF) e 164 (CNPJ
// bloqueado ou vedado na UF) da NF-e sem IE. A SEFAZ é quem decide na autorização; aqui só se orienta.
func diagnosticoExclusivoCCC(ret sefaz.ConsultaCadastroRetorno) string {
	for _, cad := range ret.Inscricoes {
		if cad.Situacao == "1" && cad.IE != "ISENTO" {
			return "Este CNPJ tem inscrição estadual ativa na UF (IE " + cad.IE + "): a NF-e sem IE seria rejeitada (163)."
		}
	}
	if ret.CStat == 111 || ret.CStat == 112 {
		return "O CNPJ consta no cadastro da UF sem inscrição ativa: confira se não está bloqueado ou vedado, caso em que a NF-e sem IE é rejeitada (164)."
	}
	return ""
}

type clienteConsultaCadastro interface {
	ConsultarCadastro(context.Context, sefaz.ConsultaCadastroChave) (sefaz.ConsultaCadastroRetorno, error)
}

func (s *Service) ConsultarCadastroSEFAZ(ctx context.Context, in ConsultaCadastroFiscalInput) (ConsultaCadastroFiscal, error) {
	if err := perms.Require(ctx, "cadastros.clientes.ver|cadastros.clientes.criar|cadastros.clientes.editar"); err != nil {
		return ConsultaCadastroFiscal{}, err
	}
	ret, simulado, err := s.consultarCadastro(ctx, in)
	if err != nil {
		return ConsultaCadastroFiscal{}, err
	}
	return sugestoesCadastro(ret, simulado)
}

// consultarCadastro faz a consulta de cadastro (CONS-CAD) já com a permissão conferida pelo chamador: serve ao cadastro de cliente e ao
// diagnóstico CCC dos locais de retirada e entrega (X-39).
func (s *Service) consultarCadastro(ctx context.Context, in ConsultaCadastroFiscalInput) (sefaz.ConsultaCadastroRetorno, bool, error) {
	chave := sefaz.ConsultaCadastroChave{UF: strings.ToUpper(strings.TrimSpace(in.UF))}
	if br.CodigoUF(chave.UF) == "" {
		return sefaz.ConsultaCadastroRetorno{}, false, apperr.InvalidMsg("Informe a UF do endereço principal do cliente.")
	}
	if strings.TrimSpace(in.CNPJ) != "" {
		chave.CNPJ = br.DocCNPJ(in.CNPJ)
		if !br.ValidCNPJ(chave.CNPJ) {
			return sefaz.ConsultaCadastroRetorno{}, false, apperr.InvalidMsg("Informe um CNPJ válido para consultar na SEFAZ.")
		}
	} else {
		chave.IE = strings.NewReplacer(".", "", "-", "", " ", "").Replace(strings.TrimSpace(in.IE))
		if !reIE.MatchString(chave.IE) || chave.IE == "ISENTO" {
			return sefaz.ConsultaCadastroRetorno{}, false, apperr.InvalidMsg("Informe o CNPJ ou uma inscrição estadual válida para consultar na SEFAZ.")
		}
	}
	if espera, ok := s.consultaCadastroLimite.Permitir(authctx.Atual(ctx).TenantID.String()); !ok {
		return sefaz.ConsultaCadastroRetorno{}, false, apperr.TooManyRequests("Muitas consultas à SEFAZ. Aguarde um minuto e tente novamente.", espera)
	}
	cfg, err := s.prepararConsultaCadastro(ctx, in.LojaID, chave.UF)
	if err != nil {
		return sefaz.ConsultaCadastroRetorno{}, false, err
	}
	amb := fiscal.Ambiente(cfg.NFe.Ambiente)
	if _, err := sefaz.URLServico(chave.UF, amb, NFe, "ConsultaCadastro", ""); err != nil {
		return sefaz.ConsultaCadastroRetorno{}, false, apperr.Conflict(fmt.Sprintf("Consulta indisponível na UF %s neste ambiente.", chave.UF))
	}
	em, err := s.emissorConsultaCadastro(ctx, cfg)
	if err != nil {
		return sefaz.ConsultaCadastroRetorno{}, false, err
	}
	if c, ok := em.(interface{ Close() }); ok {
		defer c.Close()
	}
	cliente, ok := em.(clienteConsultaCadastro)
	if !ok {
		return sefaz.ConsultaCadastroRetorno{}, false, apperr.Conflict("Consulta de cadastro indisponível no emissor atual.")
	}
	ret, err := cliente.ConsultarCadastro(ctx, chave)
	if err != nil {
		return sefaz.ConsultaCadastroRetorno{}, false, apperr.Conflict("Não foi possível consultar o cadastro na SEFAZ. Tente novamente mais tarde.")
	}
	return ret, s.configEmissao().Simulado, nil
}

func sugestoesCadastro(ret sefaz.ConsultaCadastroRetorno, simulado bool) (ConsultaCadastroFiscal, error) {
	out := ConsultaCadastroFiscal{CStat: ret.CStat, Simulado: simulado, Sugestoes: []SugestaoCadastroFiscal{}, DiagnosticoExclusivo: diagnosticoExclusivoCCC(ret)}
	switch ret.CStat {
	case 111, 112:
		for _, cad := range ret.Inscricoes {
			item := SugestaoCadastroFiscal{IE: cad.IE, Situacao: "Não habilitado"}
			if cad.Situacao == "1" {
				item.Situacao = "Habilitado"
				indicador := 1
				if cad.IE == "ISENTO" {
					indicador = 2
					item.IE = ""
				}
				item.IndicadorIE = &indicador
			}
			if !reIE.MatchString(cad.IE) {
				return ConsultaCadastroFiscal{}, apperr.Conflict("A SEFAZ retornou uma inscrição estadual inválida.")
			}
			out.Sugestoes = append(out.Sugestoes, item)
		}
	case 259:
		indicador := 9
		out.Sugestoes = append(out.Sugestoes, SugestaoCadastroFiscal{Situacao: "CNPJ sem cadastro como contribuinte na UF", IndicadorIE: &indicador})
	case 261:
		// A ausência da IE pesquisada não informa o enquadramento do cliente.
		out.Sugestoes = append(out.Sugestoes, SugestaoCadastroFiscal{Situacao: "Inscrição estadual não encontrada na UF"})
	case 108, 109, 265:
		return ConsultaCadastroFiscal{}, apperr.Conflict("Consulta indisponível na UF no momento.")
	default:
		return ConsultaCadastroFiscal{}, apperr.Conflict(fmt.Sprintf("A SEFAZ rejeitou a consulta de cadastro (cStat %d).", ret.CStat))
	}
	return out, nil
}

func (e emissorSimulado) ConsultarCadastro(ctx context.Context, chave sefaz.ConsultaCadastroChave) (sefaz.ConsultaCadastroRetorno, error) {
	if err := ctx.Err(); err != nil {
		return sefaz.ConsultaCadastroRetorno{}, err
	}
	ie := chave.IE
	if ie == "" {
		ie = "123456789"
	}
	return sefaz.ConsultaCadastroRetorno{CStat: 111, Inscricoes: []sefaz.CadastroICMS{{IE: ie, Situacao: "1"}}}, nil
}
