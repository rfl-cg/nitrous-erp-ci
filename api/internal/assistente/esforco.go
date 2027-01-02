package assistente

// IA-ESFORCO-62: o esforço de raciocínio do chat do Assistente, escolhido pela empresa em ia_config.esforco. Só o chat do sistema usa;
// WhatsApp, Telegram, resumo diário, leituras, rascunhos, pedido ditado e o atendimento ao cliente seguem com o pedido de sempre.

import (
	"context"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/apperr"
)

// IAEsforcoModelo é o modelo em uso e os níveis que ele aceita.
type IAEsforcoModelo struct {
	Provedor string   `json:"provedor" enum:"deepseek,anthropic"`
	Modelo   string   `json:"modelo" doc:"Vazio sem a chave do provedor"`
	Aceitos  []string `json:"aceitos" doc:"Níveis que é possível escolher com este modelo («padrao» sempre)"`
	Motivo   string   `json:"motivo,omitempty" required:"false" doc:"Por que há níveis indisponíveis"`
}

// saidaPorEsforco é o limite de tokens de saída de cada nível. O raciocínio conta como saída: com o limite de sempre a resposta sairia
// vazia. O razão reserva o pior caso com este número, então o teto do dia continua valendo.
var saidaPorEsforco = map[ai.Esforco]int{ai.EsforcoBaixo: 4096, ai.EsforcoAlto: 8192, ai.EsforcoMaximo: 16384}

// esforcoNoChat é o nível em vigor e o modelo que o atende. Vazios = o pedido de sempre.
type esforcoNoChat struct {
	nivel  ai.Esforco
	modelo string
}

// comEsforco põe o nível em vigor no pedido; sem nível escolhido não muda nada.
func comEsforco(req *ai.Request, e esforcoNoChat) {
	if e.nivel == "" {
		return
	}
	req.Esforco, req.Model = e.nivel, e.modelo
	if n := saidaPorEsforco[e.nivel]; n > 0 {
		req.MaxTokens = n
	}
}

// emVigor é o nível gravado pela empresa, se o modelo em uso deixa; «padrao» e o que não dá para pedir saem vazios.
func emVigor(prov ai.Provider, gravado string) esforcoNoChat {
	nivel := ai.Esforco(gravado)
	modelo, ok := ai.ModeloParaEsforco(prov.Name(), prov.DefaultModel(), nivel)
	if !ok || nivel == ai.EsforcoPadrao {
		return esforcoNoChat{}
	}
	return esforcoNoChat{nivel: nivel, modelo: modelo}
}

// esforcoDoChat é o nível em vigor da empresa. Na dúvida, o pedido de sempre.
func (s *Service) esforcoDoChat(ctx context.Context, prov ai.Provider) esforcoNoChat {
	c, err := s.ledger.LerConfig(ctx)
	if err != nil {
		return esforcoNoChat{}
	}
	return emVigor(prov, c.Esforco)
}

func (s *Service) pensaNoChat(ctx context.Context) bool {
	prov, err := s.provedor(ctx)
	return err == nil && s.esforcoDoChat(ctx, prov).nivel.Pensa()
}

// modeloDoChat descreve o modelo que atende o chat com o nível gravado e o que dá para escolher.
func (s *Service) modeloDoChat(ctx context.Context, gravado string) *IAEsforcoModelo {
	out := &IAEsforcoModelo{Provedor: s.reg.NomeIA(), Aceitos: []string{string(ai.EsforcoPadrao)}}
	prov, err := s.provedor(ctx)
	if err != nil {
		out.Motivo = "O Assistente não está ativado: falta " + s.reg.ChaveIA() + "."
		return out
	}
	out.Modelo = prov.DefaultModel()
	for _, e := range ai.Esforcos[1:] {
		if _, ok := ai.ModeloParaEsforco(prov.Name(), out.Modelo, e); ok {
			out.Aceitos = append(out.Aceitos, string(e))
		}
	}
	if len(out.Aceitos) < len(ai.Esforcos) {
		out.Motivo = motivoSemEsforco
	}
	if v := emVigor(prov, gravado); v.modelo != "" {
		out.Modelo = v.modelo
	}
	return out
}

const motivoSemEsforco = "Este modelo não permite escolher o esforço. A alteração do modelo é feita pelo administrador do sistema."

// esforcoASalvar confere o que veio. Um nível que o modelo em uso não aceita só é recusado quando muda: a tela devolve a configuração
// inteira ao ligar outra chave, e o nível gravado antes de uma troca de modelo não pode travar esse salvamento.
func (s *Service) esforcoASalvar(ctx context.Context, atual string, novo *string) (string, error) {
	if novo == nil || *novo == "" || *novo == atual {
		return atual, nil
	}
	e := ai.Esforco(*novo)
	if !e.Valido() {
		return "", apperr.Invalid(map[string]string{"esforco": "Esforço desconhecido."})
	}
	if e != ai.EsforcoPadrao {
		prov, err := s.provedor(ctx)
		if err != nil || emVigor(prov, *novo).nivel == "" {
			return "", apperr.Invalid(map[string]string{"esforco": s.modeloDoChat(ctx, atual).Motivo})
		}
	}
	return *novo, nil
}
