package ai

// IA-ESFORCO-62: esforço de raciocínio do modelo, escolhido pela empresa. «Padrão» (ou vazio) não manda campo nenhum: o corpo do pedido é o
// de sempre e o provedor usa o padrão dele. Os outros níveis só vão para os modelos que a documentação oficial diz aceitar; para os demais o
// adaptador ignora o pedido, como se fosse «Padrão».
//
// DeepSeek (https://api-docs.deepseek.com/guides/thinking_mode e /api/create-chat-completion, lidos em 25/12/2026): «reasoning_effort» aceita
// none (sem pensar), low, high (padrão) e max, em deepseek-flash, deepseek-v4-flash e deepseek-v4-pro. «deepseek-chat» é um nome antigo,
// com a descontinuação anunciada para 24/07/2026 (/updates), fora dessa lista: veja modeloEnviado.
// Anthropic (platform.claude.com/docs/en/build-with-claude/effort e /thinking/reference/configuration): «output_config.effort» low, high e max
// em claude-sonnet-5-5 e claude-haiku-5-5. Para não pensar antes, o Sonnet 5.5 usa thinking «between_tools» (não aceita «disabled») e o
// Haiku 5.5 usa «disabled». Os demais provedores compatíveis com a OpenAI não recebem nada.

import (
	"errors"
	"net/url"
	"slices"
	"strings"
)

// Esforco é o nível escolhido. O valor vazio vale o mesmo que «padrao».
type Esforco string

const (
	EsforcoPadrao Esforco = "padrao"
	EsforcoRapido Esforco = "rapido"
	EsforcoBaixo  Esforco = "baixo"
	EsforcoAlto   Esforco = "alto"
	EsforcoMaximo Esforco = "maximo"
)

// Esforcos é a lista fechada, na ordem em que a tela a mostra.
var Esforcos = []Esforco{EsforcoPadrao, EsforcoRapido, EsforcoBaixo, EsforcoAlto, EsforcoMaximo}

// Valido diz se o nível existe.
func (e Esforco) Valido() bool { return slices.Contains(Esforcos, e) }

// Pensa diz se o nível escolhido faz o modelo pensar antes de responder (a resposta demora mais e gasta mais saída).
func (e Esforco) Pensa() bool { return e == EsforcoBaixo || e == EsforcoAlto || e == EsforcoMaximo }

// ErrSemEspaco é o provedor que gastou o limite de saída inteiro pensando e não escreveu nada. A chamada foi cobrada: quem controla o gasto
// acerta o custo que vem junto na resposta.
var ErrSemEspaco = errors.New("O modelo usou todo o limite pensando e não chegou a responder. Escolha um esforço menor em Configurações do Assistente ou faça uma pergunta mais simples.")

// palavra é o valor de cada nível nos dois provedores («rapido» não tem: cada um o pede de um jeito).
var palavraEsforco = map[Esforco]string{EsforcoBaixo: "low", EsforcoAlto: "high", EsforcoMaximo: "max"}

// modelosDeepSeek aceitam o «reasoning_effort».
var modelosDeepSeek = []string{"deepseek-flash", "deepseek-v4-flash", "deepseek-v4-pro"}

// deepSeekAntigo é o nome padrão do código (em produção não há NITROUS_AI_DEEPSEEK_MODEL). Ele saiu da lista de modelos da DeepSeek
// (GET /models); nos testes reais de 26/12/2026 ainda respondia, como «deepseek-flash» sem pensar e com os mesmos tokens. Para o Assistente
// não parar quando o nome deixar de atender, a API oficial recebe o «deepseek-flash» com o raciocínio desligado (o flash pensa sozinho).
// O preço dos dois no razão é o mesmo.
const (
	deepSeekAntigo   = "deepseek-chat"
	deepSeekEsforcos = "deepseek-flash"
	deepSeekOficial  = "api.deepseek.com"
)

// modeloEnviado é o modelo que vai no pedido; é o único lugar que troca o nome antigo, para todo caminho que usa o provedor. semPensar=true
// manda desligar o raciocínio. Só vale na API oficial: outro endereço (um proxy, outro serviço) recebe o nome configurado, e outro modelo
// escolhido no ambiente segue como está.
func (o *OpenAICompat) modeloEnviado(req Request) (modelo string, semPensar bool) {
	modelo = or(req.Model, o.Model)
	if o.ID != ProvedorDeepSeek || (modelo != "" && modelo != deepSeekAntigo) {
		return modelo, false
	}
	if u, err := url.Parse(o.BaseURL); err != nil || !strings.EqualFold(u.Hostname(), deepSeekOficial) {
		return modelo, false
	}
	return deepSeekEsforcos, true
}

// ModeloParaEsforco é o modelo que atende o nível escolhido; ok=false quando o modelo em uso não deixa escolher. «Padrão» vale sempre e
// não troca nada.
func ModeloParaEsforco(provedor, modelo string, e Esforco) (string, bool) {
	if AceitaEsforco(provedor, modelo, e) {
		return modelo, true
	}
	if provedor == ProvedorDeepSeek && modelo == deepSeekAntigo && e.Valido() {
		return deepSeekEsforcos, true
	}
	return modelo, false
}

// mesmoModelo aceita o nome exato ou com o sufixo de data (claude-sonnet-5-5-20261201).
func mesmoModelo(modelo, nome string) bool {
	return modelo == nome || strings.HasPrefix(modelo, nome+"-2")
}

// AceitaEsforco diz se dá para pedir esse nível a esse modelo desse provedor. «Padrão» vale sempre.
func AceitaEsforco(provedor, modelo string, e Esforco) bool {
	switch {
	case e == "" || e == EsforcoPadrao:
		return true
	case !e.Valido():
		return false
	case provedor == ProvedorDeepSeek:
		return slices.Contains(modelosDeepSeek, modelo)
	case provedor == ProvedorAnthropic:
		return mesmoModelo(modelo, ModeloAnthropicChat) || mesmoModelo(modelo, ModeloAnthropicCurto)
	}
	return false
}

// EsforcoEfetivo é o nível que vale de fato: o escolhido, se o modelo em uso aceita; senão vazio («Padrão»).
func EsforcoEfetivo(provedor, modelo string, e Esforco) Esforco {
	if e == EsforcoPadrao || !AceitaEsforco(provedor, modelo, e) {
		return ""
	}
	return e
}

// esforcoDeepSeek é o valor de «reasoning_effort»; ok=false não manda o campo.
func esforcoDeepSeek(provedor, modelo string, e Esforco) (string, bool) {
	if provedor != ProvedorDeepSeek || EsforcoEfetivo(provedor, modelo, e) == "" {
		return "", false
	}
	if e == EsforcoRapido {
		return "none", true
	}
	return palavraEsforco[e], true
}

// aplicarEsforcoAnthropic acrescenta ao corpo o que o nível pede; «Padrão» não muda nada.
func aplicarEsforcoAnthropic(body map[string]any, modelo string, e Esforco) {
	if EsforcoEfetivo(ProvedorAnthropic, modelo, e) == "" {
		return
	}
	palavra := palavraEsforco[e]
	if e == EsforcoRapido {
		palavra = "low"
		tipo := "between_tools"
		if mesmoModelo(modelo, ModeloAnthropicCurto) {
			tipo = "disabled"
		}
		body["thinking"] = map[string]any{"type": tipo}
	}
	body["output_config"] = map[string]any{"effort": palavra}
}
