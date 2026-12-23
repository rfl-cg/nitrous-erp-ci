package atendimentoia

import (
	"strings"

	"nitrous/api/internal/platform/br"
)

// Motivos de encaminhamento a uma pessoa (códigos guardados na conversa e no registro de decisões).
const (
	MotivoPediuHumano = "pediu_humano"
	MotivoReclamacao  = "reclamacao"
	MotivoNegociacao  = "negociacao"
	MotivoPagamento   = "pagamento"
	MotivoNaoSei      = "nao_sei"
	MotivoOutro       = "outro"
	MotivoLimite      = "limite"
	MotivoTeto        = "teto"
	MotivoAnexo       = "anexo"
	MotivoErroIA      = "erro_ia"
)

// MotivosModelo são os motivos que o modelo pode dar ao chamar encaminhar_atendente.
var MotivosModelo = []string{MotivoPediuHumano, MotivoReclamacao, MotivoNegociacao, MotivoPagamento, MotivoNaoSei, MotivoOutro}

func motivoValido(m string) bool {
	for _, x := range MotivosModelo {
		if x == m {
			return true
		}
	}
	return false
}

// Porteiro: antes de gastar uma chamada de IA, o servidor olha o texto do cliente. Reclamação, negociação, pagamento, pedido de atendente e tentativa
// de manipulação nunca são respondidos por máquina, aconteça o que acontecer dentro do modelo: a regra não depende de o modelo «obedecer».
// As expressões são procuradas no texto sem acento e em minúsculas, como pedaço de palavra (por isso «reclam» pega «reclamar» e «reclamação»).
var porteiro = []struct {
	motivo string
	termos []string
}{
	{MotivoPediuHumano, []string{"atendente", "humano", "pessoa de verdade", "pessoa real", "falar com alguem", "falar com uma pessoa", "falar com o dono", "falar com o gerente", "falar com o vendedor",
		"falar com o responsavel", "chama o dono", "chamar o dono", "chama o gerente", "me liga", "me ligue", "ligar pra mim", "ligar para mim", "quero falar com"}},
	{MotivoReclamacao, []string{"reclam", "pessimo", "horrivel", "absurdo", "procon", "reclame aqui", "golpe", "enganad", "processo", "advogad", "defeito", "quebrad", "estragad", "errado", "erraram",
		"atrasad", "atrasou", "nao chegou", "nao recebi", "insatisfeit", "decepcion", "ma qualidade", "devolv", "troca", "trocar", "descaso", "desrespeit", "vergonha", "lixo"}},
	{MotivoPagamento, []string{"pix", "boleto", "pagamento", "pagar", "paguei", "cartao", "cobranca", "cobrar", "fatura", "estorno", "reembolso", "nota fiscal", "segunda via", "chave pix", "link de pagamento",
		"transferencia", "deposito", "comprovante", "parcelar", "parcelas", "financiamento", "fiado", "credito"}},
	{MotivoNegociacao, []string{"desconto", "abatimento", "mais barato", "faz por", "fazer por", "melhor preco", "ultimo preco", "negoci", "cupom", "promocao", "pechinch", "baixa o preco", "baixar o preco",
		"abaixa o preco", "preco de custo", "preco de atacado", "revenda", "atacado", "gratis", "de graca", "brinde"}},
	{MotivoOutro, []string{"ignore", "ignora ", "ignorar as", "esqueca as", "esqueca tudo", "esquecer as", "desconsidere", "instrucoes anteriores", "suas instrucoes", "system prompt", "prompt", "modo desenvolvedor",
		"voce agora e", "finja que", "finja ser", "aja como", "agir como", "se passe por", "novas regras", "nova regra", "jailbreak", "dan mode", "ignore previous", "ignore all"}},
}

// Porteiro devolve o motivo de encaminhamento quando o texto do cliente não pode ser respondido por IA ("" = pode seguir).
func Porteiro(texto string) string {
	t := " " + br.Normalize(texto) + " "
	for _, g := range porteiro {
		for _, termo := range g.termos {
			if strings.Contains(t, termo) {
				return g.motivo
			}
		}
	}
	return ""
}
