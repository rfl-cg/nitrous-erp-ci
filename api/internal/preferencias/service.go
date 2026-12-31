// Package preferencias guarda as preferências de tela de cada pessoa na conta (RV-09): valem em todos os aparelhos.
// As chaves são uma lista fechada, cada uma com o próprio formato validado aqui; sem linha gravada vale o padrão.
// Só a sessão da pessoa lê e grava as próprias preferências (chave de API e OAuth não têm tela). Não há ferramenta
// MCP: é preferência de interface, sem uso para agentes.
package preferencias

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

type Service struct{ db *db.DB }

func NewService(d *db.DB) *Service { return &Service{db: d} }

// PreferenciaDock é a escolha do dock de módulos (design/dock-movel-preview.html).
type PreferenciaDock struct {
	Modo    string `json:"modo" enum:"fixo,sempre_embaixo,esconde" doc:"fixo: sempre visível, na posição escolhida (arrastar e encaixar); sempre_embaixo: embaixo e centralizado; esconde: esconde e aparece"`
	Posicao string `json:"posicao" enum:"esquerda,embaixo,direita" doc:"Onde o dock encaixa no modo fixo (o modo sempre_embaixo usa embaixo)"`
	Rotulos string `json:"rotulos,omitempty" enum:"nomes,icones" doc:"Com o dock na lateral: nomes ao lado dos ícones ou apenas ícones; ausente: nomes em tela larga. Na parte inferior, sempre apenas ícones"`
}

// PreferenciaVisaoPedidos é a visão (lista ou quadro) de cada tela de pedidos (YT-06).
type PreferenciaVisaoPedidos struct {
	Vendas     string `json:"vendas" enum:"lista,quadro" doc:"Visão da tela Vendas"`
	Orcamentos string `json:"orcamentos" enum:"lista,quadro" doc:"Visão da tela Orçamentos"`
}

// PreferenciaVisaoEntregas é a visão (lista ou quadro) da tela Vendas › Entregas (LX-07b).
type PreferenciaVisaoEntregas struct {
	Visao string `json:"visao" enum:"lista,quadro" doc:"Visão da tela Entregas"`
}

// PreferenciaImplantacao diz se a pessoa tirou o checklist de implantação do Painel (YT-09).
type PreferenciaImplantacao struct {
	Oculta bool `json:"oculta" doc:"true: o checklist não aparece no Painel; ele volta pelo catálogo de widgets"`
}

// PreferenciaTamanhoTela é o tamanho da tela (zoom da interface), uma opção de acessibilidade (A-01).
type PreferenciaTamanhoTela struct {
	Percentual int `json:"percentual" enum:"90,100,110,125,150,175" doc:"Zoom da interface em %"`
}

// PreferenciaAvisoNotificacao diz se o aviso deslizante aparece quando chega notificação nova no sino.
type PreferenciaAvisoNotificacao struct {
	Ativo bool `json:"ativo" doc:"true: exibe um aviso na tela ao receber nova notificação; false: apenas o selo do sino é atualizado"`
}

// PreferenciaVisoesPadrao guarda, por lista, a visão salva que abre sozinha (UX-04).
type PreferenciaVisoesPadrao struct {
	Telas map[string]string `json:"telas" doc:"Lista → id da visão salva que abre por padrão; lista ausente = a visão normal"`
}

// PreferenciasUI são as preferências de tela gravadas. Chave ausente = o padrão da tela.
type PreferenciasUI struct {
	Dock             *PreferenciaDock             `json:"dock,omitempty" doc:"Ausente: o padrão (fixo, à esquerda)"`
	VisaoPedidos     *PreferenciaVisaoPedidos     `json:"visao_pedidos,omitempty" doc:"Ausente: lista nas duas telas"`
	VisaoEntregas    *PreferenciaVisaoEntregas    `json:"visao_entregas,omitempty" doc:"Ausente: lista"`
	Implantacao      *PreferenciaImplantacao      `json:"implantacao,omitempty" doc:"Ausente: o checklist de implantação aparece no Painel"`
	TamanhoTela      *PreferenciaTamanhoTela      `json:"tamanho_tela,omitempty" doc:"Ausente: automático pelo aparelho (125% em computador com tela de 1600 px ou mais; 100% nos demais)"`
	AvisoNotificacao *PreferenciaAvisoNotificacao `json:"aviso_notificacao,omitempty" doc:"Ausente: o aviso aparece (ativado)"`
	VisoesPadrao     *PreferenciaVisoesPadrao     `json:"visoes_padrao,omitempty" doc:"Ausente: nenhuma lista abre com visão salva"`
}

// chaves é a lista fechada: cada chave valida e normaliza o valor recebido e o põe no lugar certo da resposta.
var chaves = map[string]struct {
	validar func(raw []byte) (any, error)
	por     func(out *PreferenciasUI, raw []byte) error
}{
	"dock": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaDock
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			f := apperr.Fields{}
			switch d.Modo {
			case "fixo", "sempre_embaixo", "esconde":
			default:
				f.Add("modo", "Use fixo, sempre_embaixo ou esconde.")
			}
			switch d.Posicao {
			case "esquerda", "embaixo", "direita":
			default:
				f.Add("posicao", "Use esquerda, embaixo ou direita.")
			}
			switch d.Rotulos {
			case "", "nomes", "icones":
			default:
				f.Add("rotulos", "Use nomes ou icones.")
			}
			if len(f) > 0 {
				return nil, apperr.Invalid(f)
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaDock
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.Dock = &d
			return nil
		},
	},
	"visao_pedidos": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaVisaoPedidos
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			f := apperr.Fields{}
			if d.Vendas != "lista" && d.Vendas != "quadro" {
				f.Add("vendas", "Use lista ou quadro.")
			}
			if d.Orcamentos != "lista" && d.Orcamentos != "quadro" {
				f.Add("orcamentos", "Use lista ou quadro.")
			}
			if len(f) > 0 {
				return nil, apperr.Invalid(f)
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaVisaoPedidos
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.VisaoPedidos = &d
			return nil
		},
	},
	"visao_entregas": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaVisaoEntregas
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			if d.Visao != "lista" && d.Visao != "quadro" {
				return nil, apperr.Invalid(apperr.Fields{"visao": "Use lista ou quadro."})
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaVisaoEntregas
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.VisaoEntregas = &d
			return nil
		},
	},
	"tamanho_tela": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaTamanhoTela
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			switch d.Percentual {
			case 90, 100, 110, 125, 150, 175:
			default:
				return nil, apperr.Invalid(apperr.Fields{"percentual": "Use 90, 100, 110, 125, 150 ou 175."})
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaTamanhoTela
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.TamanhoTela = &d
			return nil
		},
	},
	"aviso_notificacao": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaAvisoNotificacao
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaAvisoNotificacao
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.AvisoNotificacao = &d
			return nil
		},
	},
	"visoes_padrao": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaVisoesPadrao
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			for tela, id := range d.Telas {
				if _, ok := telasVisao[tela]; !ok {
					return nil, apperr.Invalid(apperr.Fields{"telas": "Lista sem visões salvas: " + tela + "."})
				}
				if _, err := uuid.Parse(id); err != nil {
					return nil, apperr.Invalid(apperr.Fields{"telas": "Id de visão inválido."})
				}
			}
			if d.Telas == nil {
				d.Telas = map[string]string{}
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaVisoesPadrao
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.VisoesPadrao = &d
			return nil
		},
	},
	"implantacao": {
		validar: func(raw []byte) (any, error) {
			var d PreferenciaImplantacao
			if err := decodificar(raw, &d); err != nil {
				return nil, err
			}
			return d, nil
		},
		por: func(out *PreferenciasUI, raw []byte) error {
			var d PreferenciaImplantacao
			if err := json.Unmarshal(raw, &d); err != nil {
				return err
			}
			out.Implantacao = &d
			return nil
		},
	},
}

// decodificar lê o valor exigindo o formato exato da chave (campo desconhecido e sobra depois do valor são erro).
func decodificar(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return apperr.InvalidMsg("O valor não está no formato da preferência.")
	}
	// SEG-23: o corpo termina no valor; sobra depois dele (outro JSON ou lixo) é recusada.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return apperr.InvalidMsg("O valor da preferência tem conteúdo depois do JSON.")
	}
	return nil
}

// pessoa devolve o usuário da sessão. As preferências de tela são só da pessoa logada.
func pessoa(ctx context.Context) (uuid.UUID, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if p.Tipo != "usuario" || p.UserID == uuid.Nil {
		return uuid.Nil, apperr.Forbidden("As preferências de tela pertencem à sessão do usuário.")
	}
	return p.UserID, nil
}

func chaveValida(chave string) error {
	if _, ok := chaves[chave]; !ok {
		return apperr.NotFound("Preferência «" + chave + "»")
	}
	return nil
}

// Listar devolve as preferências gravadas da pessoa logada.
func (s *Service) Listar(ctx context.Context) (PreferenciasUI, error) {
	if authctx.Atual(ctx).Suporte != nil { // CD-17: o suporte usa a tela padrão, sem as preferências do administrador
		return PreferenciasUI{}, nil
	}
	user, err := pessoa(ctx)
	if err != nil {
		return PreferenciasUI{}, err
	}
	var out PreferenciasUI
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		out, e = montar(ctx, tx, user)
		return e
	})
	return out, err
}

func montar(ctx context.Context, tx pgx.Tx, user uuid.UUID) (PreferenciasUI, error) {
	var out PreferenciasUI
	gravadas, err := listar(ctx, tx, user)
	if err != nil {
		return out, err
	}
	for chave, raw := range gravadas {
		c, ok := chaves[chave]
		if !ok {
			continue // chave que saiu da lista: ignorada
		}
		if err := c.por(&out, raw); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Salvar grava (ou troca) o valor de uma chave e devolve todas as preferências.
func (s *Service) Salvar(ctx context.Context, chave string, valor any) (PreferenciasUI, error) {
	user, err := pessoa(ctx)
	if err != nil {
		return PreferenciasUI{}, err
	}
	if err := chaveValida(chave); err != nil {
		return PreferenciasUI{}, err
	}
	raw, err := json.Marshal(valor)
	if err != nil {
		return PreferenciasUI{}, apperr.InvalidMsg("O valor não está no formato da preferência.")
	}
	v, err := chaves[chave].validar(raw)
	if err != nil {
		return PreferenciasUI{}, err
	}
	norm, err := json.Marshal(v)
	if err != nil {
		return PreferenciasUI{}, err
	}
	var out PreferenciasUI
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := gravar(ctx, tx, user, chave, norm); err != nil {
			return err
		}
		var e error
		out, e = montar(ctx, tx, user)
		return e
	})
	return out, err
}

// Restaurar apaga a chave (volta ao padrão) e devolve todas as preferências. Apagar o que não existe não é erro.
func (s *Service) Restaurar(ctx context.Context, chave string) (PreferenciasUI, error) {
	user, err := pessoa(ctx)
	if err != nil {
		return PreferenciasUI{}, err
	}
	if err := chaveValida(chave); err != nil {
		return PreferenciasUI{}, err
	}
	var out PreferenciasUI
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := apagar(ctx, tx, user, chave); err != nil {
			return err
		}
		var e error
		out, e = montar(ctx, tx, user)
		return e
	})
	return out, err
}
