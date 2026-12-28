package mail

import (
	"context"
	"errors"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/observ"
)

// ErrConfigIlegivel marca o erro do ResolverConfig que é problema PERMANENTE da configuração guardada (a senha cifrada não abre, a
// chave do cofre não está configurada): a pessoa precisa corrigir a configuração, tentar de novo não adianta (ROB-67). Qualquer outro
// erro do resolvedor (banco fora, timeout) é falha de infraestrutura. Quem resolve embrulha com `%w`.
var ErrConfigIlegivel = errors.New("configuração de e-mail ilegível")

const msgConfigIlegivel = "não foi possível ler a configuração de e-mail da empresa"

// ResolverConfig devolve o servidor próprio da empresa da requisição (nil quando ela usa o da plataforma).
type ResolverConfig func(ctx context.Context) (*Config, error)

// Roteador envia pelo SMTP próprio da empresa quando ele está ligado e, sem configuração, pela plataforma.
// Decisão: com o servidor próprio ligado, uma falha dele volta como erro claro; o e-mail NÃO é reenviado pela
// plataforma (sairia com outro remetente, e a empresa nem saberia que o servidor dela está com problema).
type Roteador struct {
	Plataforma Sender
	Resolver   ResolverConfig
	// Externo é a conta Gmail ou Outlook da empresa (CON-09), quando ela a escolheu em «Enviar e-mails por». Tem precedência
	// sobre o SMTP próprio, porque a escolha é uma só. Nil não muda nada.
	Externo TransporteExterno
}

// TransporteExterno resolve o envio pela conta do provedor (Gmail ou Outlook) da empresa da requisição.
type TransporteExterno interface {
	// Selecionado diz, sem chamar o provedor, se a empresa escolheu um transporte externo.
	Selecionado(ctx context.Context) (bool, error)
	// Sender devolve o envio preso à empresa (token já renovado). Com a conta revogada ou desconectada devolve um Sender que
	// falha com a explicação: nunca cai em outro servidor.
	Sender(ctx context.Context) (Sender, error)
}

// ErroServidorProprio embrulha a falha do SMTP da empresa, para o chamador saber de onde veio.
type ErroServidorProprio struct{ Causa error }

func (e *ErroServidorProprio) Error() string { return e.Causa.Error() }
func (e *ErroServidorProprio) Unwrap() error { return e.Causa }

func (r *Roteador) config(ctx context.Context) (*Config, error) {
	if r.Resolver == nil {
		return nil, nil
	}
	return r.Resolver(ctx)
}

// Para resolve a configuração da empresa da requisição UMA vez e devolve um envio preso a ela. Chame ANTES de abrir a
// transação do banco: resolver abre uma transação própria, e fazer isso dentro de outra seguraria duas conexões do pool
// por envio (poucos envios simultâneos travariam a API). O envio devolvido não toca o banco.
//
// Falha ao ler a configuração (ROB-67): se a configuração guardada não abre (ErrConfigIlegivel), é problema da empresa e volta
// como o conflito de sempre (409, mesma frase, com a causa guardada); qualquer outra falha (banco fora) é de infraestrutura e volta
// como apperr.Indisponivel (503 com Retry-After), com a causa guardada e avisada ao Sentry. Quem chama devolve o erro como está.
func (r *Roteador) Para(ctx context.Context) (Sender, error) {
	if r.Externo != nil {
		sel, err := r.Externo.Selecionado(ctx)
		if err != nil {
			return nil, falhaConfig(ctx, err)
		}
		if sel {
			e, err := r.Externo.Sender(ctx)
			if err != nil {
				return nil, falhaConfig(ctx, err)
			}
			return e, nil
		}
	}
	c, err := r.config(ctx)
	if err != nil {
		if errors.Is(err, ErrConfigIlegivel) {
			return nil, apperr.ConflictCausa(msgConfigIlegivel, err)
		}
		return nil, falhaConfig(ctx, err)
	}
	return &envioPreso{plataforma: r.Plataforma, cfg: c}, nil
}

// falhaConfig é a falha de infraestrutura ao ler por onde a empresa envia (ROB-67): 503 com a causa guardada e avisada ao Sentry.
func falhaConfig(ctx context.Context, err error) error {
	observ.Falha(ctx, "mail.config", err)
	return apperr.IndisponivelCausa("Não foi possível ler a configuração de e-mail da empresa agora. Tente novamente em instantes.", 5*time.Second, err)
}

// Enviar resolve e envia. Não use dentro de transação (veja Para).
func (r *Roteador) Enviar(ctx context.Context, m Msg) error {
	e, err := r.Para(ctx)
	if err != nil {
		return err
	}
	return e.Enviar(ctx, m)
}

// envioPreso é o envio de uma empresa já resolvido: o servidor próprio (cfg) ou, sem ele, a plataforma.
type envioPreso struct {
	plataforma Sender
	cfg        *Config
}

func (e *envioPreso) Enviar(ctx context.Context, m Msg) error {
	if e.cfg == nil {
		if e.plataforma == nil {
			return errors.New("envio de e-mail não configurado")
		}
		return e.plataforma.Enviar(ctx, m)
	}
	if err := EnviarPelaConfig(ctx, *e.cfg, m); err != nil {
		return &ErroServidorProprio{err}
	}
	return nil
}

func (e *envioPreso) Ativo() bool {
	return e.cfg != nil || (e.plataforma != nil && e.plataforma.Ativo())
}

type resolvePara interface {
	Para(context.Context) (Sender, error)
}

// Preparar prende o envio à empresa da requisição, quando o Sender sabe resolver (o Roteador); qualquer outro
// Sender volta como veio. Chame fora de transação. Com erro de leitura da configuração, devolve o erro: o chamador
// decide se falha ou trata como "sem e-mail".
func Preparar(ctx context.Context, s Sender) (Sender, error) {
	if s == nil {
		return nil, nil
	}
	if r, ok := s.(resolvePara); ok {
		return r.Para(ctx)
	}
	return s, nil
}

// Ativo vale para a plataforma; AtivoEm considera a empresa da requisição.
func (r *Roteador) Ativo() bool { return r.Plataforma != nil && r.Plataforma.Ativo() }

// AtivoEm diz se há por onde enviar para a empresa da requisição: o servidor próprio ligado ou o da plataforma.
func (r *Roteador) AtivoEm(ctx context.Context) bool {
	if r.Externo != nil {
		if sel, err := r.Externo.Selecionado(ctx); err == nil && sel {
			return true
		}
	}
	if c, err := r.config(ctx); err == nil && c != nil {
		return true
	}
	return r.Ativo()
}

type ativoEm interface{ AtivoEm(context.Context) bool }

// AtivoPara responde se o envio está disponível para a empresa da requisição. Serve a qualquer Sender.
func AtivoPara(ctx context.Context, s Sender) bool {
	if s == nil {
		return false
	}
	if a, ok := s.(ativoEm); ok {
		return a.AtivoEm(ctx)
	}
	return s.Ativo()
}

// EnviarAviso envia uma mensagem de aviso (com o descadastro do endereço) e trata o endereço suprimido como entregue: não há o que
// repetir. Qualquer outro erro volta ao chamador, que decide se tenta de novo. Serve a todo aviso automático (agenda, sino).
func EnviarAviso(ctx context.Context, s Sender, m Msg) error {
	m.Aviso = true
	if err := s.Enviar(ctx, m); err != nil && !errors.Is(err, ErrEnderecoSuprimido) {
		return err
	}
	return nil
}
