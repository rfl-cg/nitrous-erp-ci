package notas

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/modelosemail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Textos de e-mail das notas (nota-55) ----------

// Os padrões são os textos que o sistema já enviava: enquanto a empresa não editar, o e-mail sai igual.
var emailNotaPadrao = map[string]modelosemail.Modelo{
	"nfe": {Modelo: "nfe", Assunto: "[modelo] Nº [numero] · [empresa]",
		Corpo: "Olá, [cliente].\nSegue a [modelo] Nº [numero], emitida em [data], no valor de R$ [valor]."},
	"nfse": {Modelo: "nfse", Assunto: "NFS-e Nº [numero] · [empresa]",
		Corpo: "Olá, [cliente].\nSegue a NFS-e Nº [numero], emitida em [data], no valor de R$ [valor]."},
}

// modelosEmail guarda os textos das notas; «nfe» vale para a NF-e e a NFC-e.
var modelosEmail = modelosemail.Repo{Permitidos: []string{"nfe", "nfse"}}

type ModeloEmailNota struct {
	Modelo       string    `json:"modelo" enum:"nfe,nfse"`
	Assunto      string    `json:"assunto"`
	Corpo        string    `json:"corpo"`
	Padrao       bool      `json:"padrao" doc:"A empresa ainda não editou: é o texto padrão"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type ModeloEmailNotaInput struct {
	edicao.Precondicao
	Assunto string `json:"assunto" minLength:"1" maxLength:"200"`
	Corpo   string `json:"corpo" minLength:"1" maxLength:"10000" doc:"Variáveis: [modelo], [numero], [cliente], [valor], [data], [empresa] e [link] (sem [link], o link é incluído no final)"`
}

func modeloEmailDaNota(ctx context.Context, tx pgx.Tx, modelo string) (ModeloEmailNota, error) {
	lido, achou, err := modelosEmail.Ler(ctx, tx, modelo)
	if err != nil {
		return ModeloEmailNota{}, err
	}
	m := emailNotaPadrao[modelo]
	if achou {
		m.Assunto, m.Corpo = lido.Assunto, lido.Corpo
	}
	return ModeloEmailNota{Modelo: modelo, Assunto: m.Assunto, Corpo: m.Corpo, Padrao: !achou, AtualizadoEm: time.Unix(0, 0).UTC()}, nil
}

// ListarModelosEmail devolve os dois textos (o padrão no lugar do que ainda não foi editado).
func (s *Service) ListarModelosEmail(ctx context.Context) ([]ModeloEmailNota, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []ModeloEmailNota
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		salvos, err := modelosEmail.Listar(ctx, tx)
		if err != nil {
			return err
		}
		quando := map[string]time.Time{}
		for _, m := range salvos {
			quando[m.Modelo] = m.AtualizadoEm
		}
		for _, nome := range modelosEmail.Permitidos {
			m, err := modeloEmailDaNota(ctx, tx, nome)
			if err != nil {
				return err
			}
			if t, ok := quando[nome]; ok {
				m.AtualizadoEm = t
			}
			out = append(out, m)
		}
		return nil
	})
	return out, err
}

func (s *Service) SalvarModeloEmail(ctx context.Context, modelo string, in ModeloEmailNotaInput) (ModeloEmailNota, error) {
	if err := perms.Require(ctx, "fiscal.auxiliares.editar"); err != nil {
		return ModeloEmailNota{}, err
	}
	if err := modelosEmail.Conferir(modelo); err != nil {
		return ModeloEmailNota{}, err
	}
	out := ModeloEmailNota{Modelo: modelo, Assunto: strings.TrimSpace(in.Assunto), Corpo: in.Corpo}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if out.AtualizadoEm, err = modelosEmail.Salvar(ctx, tx, modelo, in.Versao, out.Assunto, out.Corpo); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "empresa", authctx.Atual(ctx).TenantID, "modelo_email_nota_alterado", map[string]any{"modelo": modelo})
	})
	return out, err
}

// MontarEmailDaNota devolve o assunto e o corpo do e-mail: o que a pessoa escreveu no envio; senão o texto da empresa; senão o
// padrão. O link entra no fim, a menos que o texto da empresa já o tenha posto com [link].
func MontarEmailDaNota(ctx context.Context, tx pgx.Tx, modelo, assunto, corpo string, vars map[string]string, rotuloLink, link string) (string, string, error) {
	assunto, corpo = strings.TrimSpace(assunto), strings.TrimSpace(corpo)
	linkNoTexto := false
	if assunto == "" || corpo == "" {
		m, err := modeloEmailDaNota(ctx, tx, modelo)
		if err != nil {
			return "", "", err
		}
		vars["link"] = link
		if assunto == "" {
			assunto = texto.PreencherTags(m.Assunto, vars)
		}
		if corpo == "" {
			linkNoTexto = strings.Contains(m.Corpo, "[link]")
			corpo = texto.PreencherTags(m.Corpo, vars)
		}
	}
	if link != "" && !linkNoTexto {
		corpo += "\n\n" + rotuloLink + link
	}
	return assunto, corpo, nil
}
