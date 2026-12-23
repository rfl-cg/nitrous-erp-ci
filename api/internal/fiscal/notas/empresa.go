package notas

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

type InscricaoST struct {
	UF        string `json:"uf"`
	Inscricao string `json:"inscricao"`
}
type EmpresaDados struct {
	edicao.Precondicao
	AtualizadoEm    time.Time     `json:"atualizado_em,omitempty" required:"false" readOnly:"true"`
	TipoPessoa      string        `json:"tipo_pessoa" maxLength:"2"`
	RazaoSocial     string        `json:"razao_social" maxLength:"120"`
	CNPJ            string        `json:"cnpj" maxLength:"20"`
	Fantasia        string        `json:"fantasia" maxLength:"120"`
	IE              string        `json:"ie" maxLength:"20"`
	IM              string        `json:"im" maxLength:"20"`
	CNAE            string        `json:"cnae" maxLength:"14"`
	CEP             string        `json:"cep" maxLength:"9"`
	Logradouro      string        `json:"logradouro" maxLength:"120"`
	Numero          string        `json:"numero" maxLength:"20"`
	Complemento     string        `json:"complemento" maxLength:"60"`
	Bairro          string        `json:"bairro" maxLength:"60"`
	Cidade          string        `json:"cidade" maxLength:"60"`
	UF              string        `json:"uf" maxLength:"2"`
	CodigoMunicipio string        `json:"codigo_municipio" maxLength:"9"`
	Telefone        string        `json:"telefone" maxLength:"20"`
	Email           string        `json:"email" maxLength:"120"`
	Celular         string        `json:"celular" maxLength:"20"`
	Site            string        `json:"site" maxLength:"120"`
	CRT             int           `json:"crt" enum:"1,2,3"`
	RegimeEspecial  int           `json:"regime_especial" enum:"0,1,2,3,4,5,6,9"`
	InscricoesST    []InscricaoST `json:"inscricoes_st" maxItems:"27"`
}

func lerEmpresa(ctx context.Context, tx pgx.Tx, id uuid.UUID) (EmpresaDados, error) {
	var out EmpresaDados
	if err := garantirFiscalLoja(ctx, tx, id); err != nil {
		return out, err
	}
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT to_jsonb(f) || jsonb_build_object('atualizado_em',l.updated_at,'razao_social',coalesce(l.razao_social,''),'cnpj',coalesce(l.cnpj,''),'regime_especial',coalesce(n.regime_especial,0),'inscricoes_st',coalesce((SELECT jsonb_agg(jsonb_build_object('uf',s.uf,'inscricao',s.inscricao) ORDER BY s.uf) FROM loja_inscricoes_st s WHERE s.loja_id=l.id),'[]'::jsonb)) FROM lojas l JOIN fiscal_lojas f ON f.loja_id=l.id LEFT JOIN nfse_lojas n ON n.loja_id=l.id WHERE l.id=$1`, id).Scan(&raw)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}
func (s *Service) ObterEmpresa(ctx context.Context, id uuid.UUID) (EmpresaDados, error) {
	var out EmpresaDados
	if err := perms.Require(ctx, "config.empresa|fiscal.auxiliares.ver"); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, id)
		if err != nil {
			return err
		}
		out, err = lerEmpresa(ctx, tx, loja)
		return err
	})
	return out, err
}
func (s *Service) SalvarEmpresa(ctx context.Context, id uuid.UUID, in EmpresaDados) (EmpresaDados, error) {
	if err := perms.Require(ctx, "config.empresa"); err != nil {
		return EmpresaDados{}, err
	}
	f := apperr.Fields{}
	in.TipoPessoa = strings.ToUpper(strings.TrimSpace(in.TipoPessoa))
	if in.TipoPessoa != "PF" && in.TipoPessoa != "PJ" {
		f.Add("tipo_pessoa", "Escolha pessoa física ou jurídica.")
	}
	in.RazaoSocial, in.Fantasia, in.Logradouro, in.Numero = strings.TrimSpace(in.RazaoSocial), strings.TrimSpace(in.Fantasia), strings.TrimSpace(in.Logradouro), strings.TrimSpace(in.Numero)
	in.Complemento, in.Bairro, in.Cidade = strings.TrimSpace(in.Complemento), strings.TrimSpace(in.Bairro), strings.TrimSpace(in.Cidade)
	in.Telefone, in.Celular, in.Email, in.Site = strings.TrimSpace(in.Telefone), strings.TrimSpace(in.Celular), strings.TrimSpace(in.Email), strings.TrimSpace(in.Site)
	in.IM, in.CNAE, in.CEP, in.UF, in.CodigoMunicipio = normalizarLocalFiscal(f, in.IM, in.CNAE, in.CEP, in.UF, in.CodigoMunicipio)
	in.CodigoMunicipio = codigoMunicipioPorLocal(in.CodigoMunicipio, in.Cidade, in.UF)
	// A NF-e do Nitrous emite por loja com CNPJ: pessoa física fica fora (PENDENCIAS.md, CF-03).
	if in.TipoPessoa == "PF" {
		f.Add("tipo_pessoa", "A nota fiscal da loja é emitida com CNPJ. Escolha pessoa jurídica.")
	}
	in.CNPJ = br.DocCNPJ(in.CNPJ)
	in.IE = strings.ToUpper(strings.NewReplacer(".", "", "-", "", "/", "").Replace(strings.TrimSpace(in.IE)))
	if in.CRT < 1 || in.CRT > 3 {
		f.Add("crt", "Regime inválido.")
	}
	if in.RegimeEspecial < 0 || in.RegimeEspecial > 9 || in.RegimeEspecial == 7 || in.RegimeEspecial == 8 {
		f.Add("regime_especial", "Regime especial inválido.")
	}
	seen := map[string]bool{}
	for i, st := range in.InscricoesST {
		st.UF = strings.ToUpper(strings.TrimSpace(st.UF))
		st.Inscricao = strings.ToUpper(strings.NewReplacer(".", "", "-", "", "/", "").Replace(strings.TrimSpace(st.Inscricao)))
		in.InscricoesST[i] = st
		if !br.UFValida(st.UF) || seen[st.UF] || !reIE.MatchString(st.Inscricao) || st.Inscricao == "ISENTO" {
			f.Add("inscricoes_st", "Informe UF única e inscrição numérica de 2 a 14 dígitos.")
		}
		seen[st.UF] = true
	}
	if err := f.Err(); err != nil {
		return EmpresaDados{}, err
	}
	var out EmpresaDados
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaAlvo(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, in.Versao); err != nil {
			return err
		}
		if err = garantirFiscalLoja(ctx, tx, loja); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, loja); err != nil {
			return err
		}
		antes, err := lerEmpresa(ctx, tx, loja)
		if err != nil {
			return err
		}
		// Só o que o usuário mudou é conferido com rigor: o Fiscal aceita salvar alguns campos vazios
		// ou de outra UF, e isso não pode travar a gravação de outros campos aqui.
		g := apperr.Fields{}
		validarMudancas(g, antes, in)
		if err = g.Err(); err != nil {
			return err
		}
		if in.CNPJ != antes.CNPJ {
			// Mesma trava do Fiscal: a troca do CNPJ respeita a numeração por CNPJ.
			if err = numeracao.ValidarCNPJLoja(ctx, tx, loja, in.CNPJ); err != nil {
				return err
			}
		}
		if mudaEmissao(antes, in) {
			if err = perms.Require(ctx, "fiscal.auxiliares.editar"); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE lojas SET razao_social=NULLIF($2,''),cnpj=NULLIF($3,'') WHERE id=$1`, loja, in.RazaoSocial, in.CNPJ); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE fiscal_lojas SET tipo_pessoa=$2,fantasia=$3,ie=$4,im=$5,cnae=$6,cep=$7,logradouro=$8,numero=$9,complemento=$10,bairro=$11,cidade=$12,uf=$13,codigo_municipio=$14,telefone=$15,email=$16,celular=$17,site=$18,crt=$19,updated_at=now() WHERE loja_id=$1`, loja, in.TipoPessoa, in.Fantasia, in.IE, in.IM, in.CNAE, in.CEP, in.Logradouro, in.Numero, in.Complemento, in.Bairro, in.Cidade, in.UF, in.CodigoMunicipio, in.Telefone, in.Email, in.Celular, in.Site, in.CRT); err != nil {
			return err
		}
		// A configuração da NFS-e só nasce quando há o que gravar nela (regra 11: salvar a empresa não a cria).
		var regime string
		var especial int
		err = tx.QueryRow(ctx, `SELECT regime, regime_especial FROM nfse_lojas WHERE loja_id=$1 FOR UPDATE`, loja).Scan(&regime, &especial)
		switch {
		case err == pgx.ErrNoRows:
			if in.RegimeEspecial != 0 {
				if _, err = tx.Exec(ctx, `INSERT INTO nfse_lojas(tenant_id,loja_id,regime,regime_especial) VALUES(app_tenant(),$1,$2,$3)`, loja, regimeNFSeDoCRT(in.CRT), in.RegimeEspecial); err != nil {
					return err
				}
			}
		case err != nil:
			return err
		default:
			if regime == regimeNFSeDoCRT(antes.CRT) {
				regime = regimeNFSeDoCRT(in.CRT)
			}
			if regime != "" && (in.RegimeEspecial != especial || in.CRT != antes.CRT) {
				if _, err = tx.Exec(ctx, `UPDATE nfse_lojas SET regime=$3,regime_especial=$2,updated_at=now() WHERE loja_id=$1`, loja, in.RegimeEspecial, regime); err != nil {
					return err
				}
			}
		}
		if in.CRT != antes.CRT {
			if err = DesfazerIBSCBSProducao(ctx, tx, loja); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `DELETE FROM loja_inscricoes_st WHERE loja_id=$1`, loja); err != nil {
			return err
		}
		for _, st := range in.InscricoesST {
			if _, err = tx.Exec(ctx, `INSERT INTO loja_inscricoes_st(tenant_id,loja_id,uf,inscricao) VALUES(app_tenant(),$1,$2,$3)`, loja, st.UF, st.Inscricao); err != nil {
				return err
			}
		}
		if err = audit.Log(ctx, tx, "fiscal_loja", loja, "dados_empresa_atualizados", nil); err != nil {
			return err
		}
		out, err = lerEmpresa(ctx, tx, loja)
		return err
	})
	return out, err
}

// regimeNFSeDoCRT é o regime da NFS-e que acompanha o CRT enquanto a loja não escolheu outro.
func regimeNFSeDoCRT(crt int) string {
	switch crt {
	case 2:
		return "sn_excesso"
	case 3:
		return "normal"
	}
	return "sn"
}

// mudaEmissao diz se o salvamento altera algo que entra na emissão fiscal (exige também fiscal.auxiliares.editar): regime, regime especial, IE, IM, razão social (emitente), CNPJ, CNAE, município, tipo, inscrições ST e o endereço/contato do emitente (fantasia, CEP, logradouro, número, complemento, bairro, cidade, UF, telefone e e-mail). Celular e site são só cadastrais.
func mudaEmissao(a, b EmpresaDados) bool {
	if a.CRT != b.CRT || a.IE != b.IE || a.IM != b.IM || a.RazaoSocial != b.RazaoSocial || a.RegimeEspecial != b.RegimeEspecial || a.CNPJ != b.CNPJ || a.CNAE != b.CNAE || a.CodigoMunicipio != b.CodigoMunicipio || a.TipoPessoa != b.TipoPessoa || a.Fantasia != b.Fantasia || a.CEP != b.CEP || a.Logradouro != b.Logradouro || a.Numero != b.Numero || a.Complemento != b.Complemento || a.Bairro != b.Bairro || a.Cidade != b.Cidade || a.UF != b.UF || a.Telefone != b.Telefone || a.Email != b.Email || len(a.InscricoesST) != len(b.InscricoesST) {
		return true
	}
	antes := map[InscricaoST]bool{}
	for _, st := range a.InscricoesST {
		antes[st] = true
	}
	for _, st := range b.InscricoesST {
		if !antes[st] {
			return true
		}
	}
	return false
}

// validarMudancas confere, com rigor, apenas os campos que diferem do que está gravado.
func validarMudancas(f apperr.Fields, antes, in EmpresaDados) {
	if in.RazaoSocial != antes.RazaoSocial && in.RazaoSocial == "" {
		f.Add("razao_social", "Informe a razão social.")
	}
	obrigatorios := []struct {
		campo, antes, novo, msg string
	}{
		{"fantasia", antes.Fantasia, in.Fantasia, "Informe o nome fantasia."},
		{"email", antes.Email, in.Email, "Preencha este campo."},
		{"telefone", antes.Telefone, in.Telefone, "Preencha este campo."},
		{"cep", antes.CEP, in.CEP, "Preencha este campo."},
		{"logradouro", antes.Logradouro, in.Logradouro, "Preencha este campo."},
		{"numero", antes.Numero, in.Numero, "Preencha este campo."},
		{"bairro", antes.Bairro, in.Bairro, "Preencha este campo."},
		{"cidade", antes.Cidade, in.Cidade, "Preencha este campo."},
		{"uf", antes.UF, in.UF, "Preencha este campo."},
	}
	for _, o := range obrigatorios {
		if o.novo != o.antes && o.novo == "" {
			f.Add(o.campo, o.msg)
		}
	}
	if in.CNPJ != antes.CNPJ && in.CNPJ != "" && !br.ValidCNPJ(in.CNPJ) {
		f.Add("cnpj", "Documento inválido.")
	}
	if in.IE != antes.IE && in.IE != "" && !reIE.MatchString(in.IE) {
		f.Add("ie", "Informe só números ou ISENTO.")
	}
	if in.Email != antes.Email && in.Email != "" && !texto.EmailValido(in.Email) {
		f.Add("email", "E-mail inválido.")
	}
	if (in.CodigoMunicipio != antes.CodigoMunicipio || in.UF != antes.UF) && len(in.CodigoMunicipio) == 7 && in.UF != "" && br.CodigoUF(in.UF) != "" && in.CodigoMunicipio[:2] != br.CodigoUF(in.UF) {
		f.Add("codigo_municipio", "O código IBGE não é de um município deste estado.")
	}
}
