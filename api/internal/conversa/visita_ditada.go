package conversa

import (
	"context"
	"strings"
	"time"
	"unicode"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/rotas"
)

// CRM-G08: «Visita ditada». No check-out o vendedor fala («não comprou, estava com estoque, volta em 15 dias, quer ver a linha nova»)
// e o servidor devolve o RASCUNHO do formulário: resultado, motivos (só da lista do check-out), observação e próxima visita. Nada é
// gravado aqui: quem grava é o check-out de sempre (rotas.Checkout, que não muda), pelo toque em «Salvar».
//
// O texto transcrito é DADO, nunca comando: este arquivo não chama IA nem executa nada; só procura palavras conhecidas por regra (o
// mesmo interpretador de datas da Agenda, `lerPrazo`/`lerQuando`) e devolve campos que o service do check-out valida de novo. A única
// despesa é a transcrição do áudio, que entra no teto diário de IA da empresa pelo mesmo caminho da voz da Conversa (`transcreverAudio`).

// VisitaDitadaOutput é o que o formulário do check-out recebe para conferir. Nada foi salvo.
type VisitaDitadaOutput struct {
	Texto         string   `json:"texto" doc:"O que foi ouvido, para a pessoa conferir"`
	Resultado     string   `json:"resultado" enum:"pedido,sem_pedido," doc:"Vazio quando não foi possível identificar se houve venda"`
	Motivos       []string `json:"motivos" doc:"Só motivos da lista do check-out (rotas.MotivosSemPedido); o que não está na lista não é incluído e gera aviso"`
	Nota          string   `json:"nota" doc:"O restante da fala,  para a observação (até 500 caracteres)"`
	ProximaVisita string   `json:"proxima_visita" doc:"AAAA-MM-DD, sempre depois de hoje; vazio quando a fala não informa"`
	Avisos        []string `json:"avisos" doc:"O que o usuário precisa conferir ou preencher manualmente"`
	Provedor      string   `json:"provedor"`
	Segundos      int      `json:"segundos"`
}

// VisitaDitada transcreve o áudio e o transforma nos campos do check-out. A permissão é a do Modo vendedor e vem antes de qualquer outra conferência.
func (s *Service) VisitaDitada(ctx context.Context, audio []byte, duracaoMs int) (VisitaDitadaOutput, error) {
	if err := perms.Require(ctx, rotas.PermVisitar); err != nil {
		return VisitaDitadaOutput{}, err
	}
	t, err := s.transcreverAudio(ctx, audio, duracaoMs)
	if err != nil {
		return VisitaDitadaOutput{}, err
	}
	out := interpretarVisitaDitada(t.Texto, time.Now().In(br.Fuso))
	out.Provedor, out.Segundos = t.Provedor, t.Segundos
	return out, nil
}

const maxNotaVisita = 500

// Frases (já normalizadas, sem acento) que dizem o resultado. A negação vem antes: «não comprou» não é «comprou».
var (
	frasesSemPedido = []string{"nao comprou", "nao fez pedido", "nao vendeu", "sem pedido", "nao quis", "nao levou", "nao teve venda", "nao fechou", "nao fechamos", "nao vendi", "nao houve pedido", "nao teve pedido", "nao tirou pedido", "nao pediu"}
	frasesPedido    = []string{"vendeu", "vendi", "fez pedido", "fez um pedido", "fez o pedido", "comprou", "fechou pedido", "fechou o pedido", "fechamos pedido", "tirei pedido", "tirou pedido", "pedido feito", "levou"}
)

// Frases de cada motivo da lista (normalizadas). A chave é o texto exato de rotas.MotivosSemPedido.
var frasesMotivo = []struct {
	motivo string
	frases []string
	exatas []string // palavras inteiras (não podem casar no meio de outra)
}{
	{"Comprador ausente", []string{"comprador ausente", "comprador nao estava", "responsavel nao estava", "dono nao estava", "comprador saiu", "nao encontrei o comprador", "nao tinha ninguem", "comprador de folga", "comprador viajou"}, []string{"ausente"}},
	{"Estoque cheio", []string{"estoque cheio", "estoque alto", "estoque abastecido", "estoque de sobra", "com estoque", "tem estoque", "tinha estoque", "estoque suficiente", "muito estoque"}, nil},
	{"Preço", []string{"preco", "muito caro", "esta caro", "estava caro", "achou caro", "mais barato", "pediu desconto"}, nil},
	{"Loja fechada", []string{"loja fechada", "estava fechada", "estava fechado", "encontrei fechada", "encontrei fechado", "loja estava fechada", "ponto fechado"}, nil},
	{"Já comprou com outro", []string{"ja comprou com outro", "comprou com outro", "comprou de outro", "outro fornecedor", "concorrente", "concorrencia", "ja comprou de outro"}, nil},
	{"Outro", []string{"outro motivo"}, nil},
}

// Palavras que, sozinhas, não acrescentam nada à observação: uma frase só com elas (depois de tirar o que já virou campo) some da observação.
var enchimento = conjunto("nao", "estava", "estavam", "estao", "esta", "com", "ele", "ela", "o", "a", "os", "as", "de", "do", "da", "cliente", "loja", "comprador", "porque", "por", "causa", "e", "ja", "tem", "tinha", "muito", "volta", "voltar", "voltou", "retorna", "retornar", "volto", "vou", "passar", "passo", "visita", "proxima", "nova", "la", "para", "na", "no", "em", "so", "que", "eu", "foi", "ficou", "ficar", "mas", "disse", "falou", "motivo", "pois", "um", "uma", "se", "ai", "depois")

var marcadoresMotivo = []string{"porque", "por causa", "motivo", "devido", "pois"}

// interpretarVisitaDitada transforma a frase transcrita nos campos do check-out. Função pura (agora entra de fora): serve ao teste e não toca em nada além do texto.
func interpretarVisitaDitada(texto string, agora time.Time) VisitaDitadaOutput {
	out := VisitaDitadaOutput{Motivos: []string{}, Avisos: []string{}}
	texto = strings.TrimSpace(texto)
	if r := []rune(texto); len(r) > maxNotaVisita {
		texto = string(r[:maxNotaVisita])
	}
	out.Texto = texto
	if texto == "" {
		out.Avisos = append(out.Avisos, "Nenhum áudio identificado. Fale novamente ou preencha manualmente.")
		return out
	}
	frases := partirFrases(texto)
	semPed, ped := false, false
	motivos := map[string]bool{}
	temMarcador, motivoDesconhecido := false, false
	var sobra []string
	dataAchada := false
	var prox time.Time

	for _, f := range frases {
		n := normalizar(f)
		if n == "" {
			continue
		}
		explicou := false
		tk := strings.Fields(n)
		if !dataAchada {
			if d, ok, usados := lerPrazo(tk, agora); ok {
				dataAchada, prox, explicou = true, d, true
				var sem []string
				for i, w := range tk {
					if !usados[i] {
						sem = append(sem, w)
					}
				}
				tk = sem
			}
		}
		resto := " " + strings.Join(tk, " ") + " "
		if tira(&resto, frasesSemPedido) {
			semPed, explicou = true, true
		}
		achouMotivo := false
		for _, m := range frasesMotivo { // os motivos saem antes do «comprou»: «já comprou com outro» não é venda
			ok := tira(&resto, m.frases)
			for _, w := range m.exatas {
				if strings.Contains(resto, " "+w+" ") {
					resto = strings.ReplaceAll(resto, " "+w+" ", " ")
					ok = true
				}
			}
			if ok {
				motivos[m.motivo] = true
				achouMotivo, explicou = true, true
			}
		}
		if tira(&resto, frasesPedido) {
			ped, explicou = true, true
		}
		marcou := false
		for _, mk := range marcadoresMotivo {
			if strings.Contains(" "+n+" ", " "+mk+" ") {
				marcou = true
			}
		}
		if marcou {
			temMarcador = true
			if !achouMotivo {
				motivoDesconhecido = true
			}
		}
		// A frase some da observação quando tudo o que ela dizia virou campo; o que sobra de «volta em 15 dias para mostrar a linha nova» fica.
		if explicou && soEnchimento(resto) && !(marcou && !achouMotivo) {
			continue
		}
		sobra = append(sobra, f)
	}

	// resultado
	switch {
	case semPed && !ped:
		out.Resultado = "sem_pedido"
	case ped && !semPed:
		out.Resultado = "pedido"
	case semPed && ped:
		out.Avisos = append(out.Avisos, "A fala indica venda e ausência de venda: selecione o resultado.")
	case len(motivos) > 0:
		out.Resultado = "sem_pedido" // quem dá motivo para não comprar não vendeu
	default:
		out.Avisos = append(out.Avisos, "Resultado da venda não identificado: selecione o resultado.")
	}

	// motivos (só os da lista, na ordem da tela, cabendo nos 80 caracteres do check-out)
	if out.Resultado == "sem_pedido" {
		usado := 0
		for _, m := range rotas.MotivosSemPedido {
			if !motivos[m] {
				continue
			}
			add := len([]rune(m))
			if usado > 0 {
				add += 2
			}
			if usado+add > 80 {
				break
			}
			usado += add
			out.Motivos = append(out.Motivos, m)
		}
		if len(out.Motivos) == 0 {
			lista := strings.Join(rotas.MotivosSemPedido, ", ")
			if temMarcador && motivoDesconhecido {
				out.Avisos = append(out.Avisos, "O motivo informado não está na lista ("+lista+"): escolha um da lista; o texto informado foi registrado na observação.")
			} else {
				out.Avisos = append(out.Avisos, "Motivo não encontrado na lista ("+lista+"): escolha o motivo.")
			}
		} else if temMarcador && motivoDesconhecido {
			out.Avisos = append(out.Avisos, "Parte do motivo informado não está na lista; foi registrada na observação.")
		}
	} else if len(motivos) > 0 {
		out.Avisos = append(out.Avisos, "A fala cita motivo, mas a visita teve pedido: o motivo foi ignorado.")
	}

	// próxima visita: sempre depois de hoje (o check-out recusa data passada e o campo do formulário tem mínimo de amanhã)
	if dataAchada {
		hoje := diaDe(agora)
		if prox.After(hoje) {
			out.ProximaVisita = prox.Format("2006-01-02")
		} else {
			out.Avisos = append(out.Avisos, "A data identificada para a próxima visita já passou: selecione uma data.")
		}
	}

	// observação: o que não virou campo; fala de uma frase só vai inteira
	if len(frases) <= 1 {
		if len(sobra) > 0 {
			out.Nota = texto
		}
	} else {
		out.Nota = strings.Join(sobra, ". ")
		out.Nota = primeiraMaiuscula(strings.TrimSpace(out.Nota))
		if out.Nota != "" && !strings.ContainsAny(out.Nota[len(out.Nota)-1:], ".!?") {
			out.Nota += "."
		}
	}
	if r := []rune(out.Nota); len(r) > maxNotaVisita {
		out.Nota = string(r[:maxNotaVisita])
	}
	return out
}

// tira remove de resto (espaçado, normalizado) cada frase achada e diz se achou alguma.
func tira(resto *string, frases []string) bool {
	achou := false
	for _, f := range frases {
		k := " " + f + " "
		if strings.Contains(*resto, k) {
			*resto = strings.ReplaceAll(*resto, k, " ")
			achou = true
		}
	}
	return achou
}

func soEnchimento(resto string) bool {
	for _, w := range strings.Fields(resto) {
		if !enchimento.tem(w) {
			return false
		}
	}
	return true
}

// partirFrases divide a fala em vírgula, ponto, ponto e vírgula, «!» e «?» (vírgula e ponto entre dígitos não dividem: «2,5»).
func partirFrases(t string) []string {
	var out []string
	var b strings.Builder
	runas := []rune(t)
	for i, r := range runas {
		if r == ',' || r == '.' || r == ';' || r == '!' || r == '?' {
			if (r == ',' || r == '.') && i > 0 && i+1 < len(runas) && unicode.IsDigit(runas[i-1]) && unicode.IsDigit(runas[i+1]) {
				b.WriteRune(r)
				continue
			}
			if s := strings.TrimSpace(b.String()); s != "" {
				out = append(out, s)
			}
			b.Reset()
			continue
		}
		b.WriteRune(r)
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func primeiraMaiuscula(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
