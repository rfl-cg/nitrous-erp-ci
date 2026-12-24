package acesso

import (
	"context"

	"github.com/google/uuid"
)

// Explicacao é a decisão em texto, no formato estável da API e do MCP (spec §6.6).
type Explicacao struct {
	DecisaoID uuid.UUID `json:"decisao_id"`
	Efeito    string    `json:"efeito"`
	Motivos   []Motivo  `json:"motivos"`
	Texto     string    `json:"texto"`
}

// Explicar gera o texto em pt-BR e atribui o decisao_id (UUIDv7) que a decisão ainda não tem. Não revela dados de outras pessoas:
// no modo compatível só diz qual regra casou ou que nenhuma casou.
func Explicar(_ context.Context, d Decisao) Explicacao {
	if d.ID == uuid.Nil {
		d.ID = uuid.Must(uuid.NewV7())
	}
	texto := "Nenhuma regra foi avaliada."
	if len(d.Motivos) > 0 {
		m := d.Motivos[0]
		switch m.Codigo {
		case MotivoConcedida:
			texto = "Permitido: " + string(m.Acao) + " está concedida" + de(m.Origem) + " (regra «" + m.Regra + "»)."
		case MotivoAusente:
			texto = "Negado: " + string(m.Acao) + " não está concedida" + de(m.Origem) + "."
		case MotivoSemLogin:
			texto = "Negado: não há pessoa autenticada."
		}
	}
	return Explicacao{DecisaoID: d.ID, Efeito: d.Efeito.String(), Motivos: d.Motivos, Texto: texto}
}

func de(origem string) string {
	switch origem {
	case "escopo":
		return " ao escopo da chave"
	case "vinculo":
		return " ao vínculo do contador"
	case "grupo":
		return " ao grupo de acesso"
	}
	return ""
}
