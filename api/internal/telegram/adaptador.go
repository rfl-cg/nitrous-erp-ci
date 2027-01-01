package telegram

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	"nitrous/api/internal/platform/mensageria"
)

// Adaptador é o provedor «telegram_bot» da mensageria: entrega as mensagens da fila (espelho do sino, avisos ao cliente) pela Bot API.
// O token vem do cofre da empresa (Conta.Credenciais["token"], bot próprio); sem ele vale o bot da plataforma (NITROUS_TELEGRAM_BOT_TOKEN).
type Adaptador struct {
	C               *Cliente
	TokenPlataforma string

	mu     sync.Mutex
	vistos map[string]int64 // Chave de idempotência → id da mensagem já aceita
	ordem  []string
}

func (a *Adaptador) Nome() string     { return mensageria.ProvedorTelegramBot }
func (a *Adaptador) Tipos() []string  { return []string{mensageria.CanalTelegram} }
func (a *Adaptador) Disponivel() bool { return true }

// Token escolhe o token da conta: o próprio da empresa ou o da plataforma.
func (a *Adaptador) token(c mensageria.Conta) string {
	if t := strings.TrimSpace(c.Credenciais["token"]); t != "" {
		return t
	}
	return a.TokenPlataforma
}

// Enviar entrega uma mensagem de texto. Deduplica pela Chave (o Telegram não deduplica): se a fila reenviar depois de uma queda,
// o resultado da primeira vez volta sem mandar de novo. Só vale na memória deste processo; a janela de dupla entrega é a de uma queda
// entre o aceite do Telegram e a gravação do resultado.
func (a *Adaptador) Enviar(ctx context.Context, c mensageria.Conta, m mensageria.Mensagem) (mensageria.Resultado, error) {
	if m.Tipo != mensageria.TipoTexto {
		return mensageria.Resultado{}, mensageria.Permanente(mensageria.Falha("tipo_nao_suportado", "atualmente o Telegram envia apenas texto", errors.New("tipo "+m.Tipo)))
	}
	tok := a.token(c)
	if tok == "" {
		return mensageria.Resultado{}, mensageria.Permanente(mensageria.Falha("sem_bot", "o Telegram não está configurado", errors.New("sem token")))
	}
	if m.Chave != "" {
		a.mu.Lock()
		id, ok := a.vistos[m.Chave]
		a.mu.Unlock()
		if ok {
			return mensageria.Resultado{IDExterno: strconv.FormatInt(id, 10)}, nil
		}
	}
	var botoes [][]BotaoInline
	for _, linha := range m.Botoes {
		var l []BotaoInline
		for _, b := range linha {
			l = append(l, BotaoInline{Text: b.Texto, CallbackData: b.Dados, URL: b.URL})
		}
		botoes = append(botoes, l)
	}
	id, err := a.C.Enviar(ctx, tok, m.Destino, m.Texto, botoes)
	if err != nil {
		var e *Erro
		if errors.As(err, &e) {
			cod, seguro := e.Seguro()
			err = mensageria.Falha(cod, seguro, err)
			if e.Definitivo() {
				return mensageria.Resultado{}, mensageria.Permanente(err)
			}
		}
		return mensageria.Resultado{}, err
	}
	if m.Chave != "" {
		a.mu.Lock()
		if a.vistos == nil {
			a.vistos = map[string]int64{}
		}
		a.vistos[m.Chave] = id
		a.ordem = append(a.ordem, m.Chave)
		if len(a.ordem) > 5000 {
			delete(a.vistos, a.ordem[0])
			a.ordem = a.ordem[1:]
		}
		a.mu.Unlock()
	}
	return mensageria.Resultado{IDExterno: strconv.FormatInt(id, 10)}, nil
}
