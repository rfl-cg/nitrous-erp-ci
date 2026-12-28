package canais

import (
	"errors"
	"testing"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
)

func TestErroDaConta(t *testing.T) {
	// Os textos das 9 ações de hoje: a regra 11 manda não mudar uma palavra.
	acoes := []string{"importar", "ressincronizar", "sincronizar", "publicar", "responder", "enviar mensagens", "importar pedidos"}
	for _, a := range acoes {
		if err := erroDaConta(SituacaoDesconectada, a); !conflito(err, "A conta está desconectada.") {
			t.Errorf("desconectada (%s): %v", a, err)
		}
		if err := erroDaConta(SituacaoReconectar, a); !conflito(err, "A conta precisa ser reconectada antes de "+a+".") {
			t.Errorf("reconectar (%s): %v", a, err)
		}
		if err := erroDaConta(SituacaoConectada, a); err != nil {
			t.Errorf("conectada (%s): %v", a, err)
		}
	}
	// Sem ação (contaDoAnuncio, repasses): só a desconexão recusa; reconectar passa, como sempre.
	if err := erroDaConta(SituacaoDesconectada, ""); !conflito(err, "A conta está desconectada.") {
		t.Errorf("desconectada sem ação: %v", err)
	}
	for _, sit := range []string{SituacaoReconectar, SituacaoConectada, ""} {
		if err := erroDaConta(sit, ""); err != nil {
			t.Errorf("%q sem ação deveria passar: %v", sit, err)
		}
	}
}

func conflito(err error, msg string) bool {
	var e *apperr.Error
	return errors.As(err, &e) && e.Kind == apperr.KindConflict && e.Msg == msg
}

// A ordem das recusas de ResponderPergunta é a de antes do DUP-205.
func TestRecusaDeResponderMantemAOrdem(t *testing.T) {
	agora := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	futuro := agora.Add(time.Minute)
	passado := agora.Add(-time.Minute)
	casos := []struct {
		nome, estado, situacao string
		ate                    *time.Time
		quer                   string // vazio = passa
	}{
		{"livre", "aberta", SituacaoConectada, nil, ""},
		{"envio vencido passa", "aberta", SituacaoConectada, &passado, ""},
		{"respondida vence tudo", conector.PerguntaRespondida, SituacaoDesconectada, &futuro, "Esta pergunta já foi respondida."},
		{"encerrada vence a conta", conector.PerguntaEncerrada, SituacaoDesconectada, &futuro, "O canal encerrou esta pergunta; não é mais possível responder."},
		{"desconectada vence o envio", "aberta", SituacaoDesconectada, &futuro, "A conta está desconectada."},
		{"reconectar vence o envio", "aberta", SituacaoReconectar, &futuro, "A conta precisa ser reconectada antes de responder."},
		{"envio em andamento", "aberta", SituacaoConectada, &futuro, "Já há uma resposta sendo enviada a esta pergunta. Aguarde um instante."},
	}
	for _, c := range casos {
		err := recusaDeResponder(c.estado, c.situacao, c.ate, agora)
		if c.quer == "" {
			if err != nil {
				t.Errorf("%s: %v", c.nome, err)
			}
			continue
		}
		if !conflito(err, c.quer) {
			t.Errorf("%s: %v, queria %q", c.nome, err, c.quer)
		}
	}
}
