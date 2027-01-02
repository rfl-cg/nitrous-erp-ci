package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/observ"
)

// Conversa é o que a ponte precisa do T3, sempre na conversa da configuração local.
type Conversa interface {
	// Posicao é a posição do item mais recente da conversa (-1 se vazia).
	Posicao(ctx context.Context) (int, error)
	// Enviar manda a mensagem com a chave contra repetição e devolve a execução, se o T3 a informar.
	Enviar(ctx context.Context, mensagem, chave string) (string, error)
	// Achar procura, depois da posição, a mensagem enviada que contém a marca.
	Achar(ctx context.Context, desde int, marca string) (run string, achou bool, err error)
	// Aguardar faz uma espera pela execução; terminou=false quer dizer que ela continua.
	Aguardar(ctx context.Context, run string) (situacao string, terminou bool, err error)
	// Resposta é a última resposta do assistente na execução.
	Resposta(ctx context.Context, desde int, run string) (string, error)
	Close() error
}

const tetoResposta = 20000

// errConversaLonga: há itens demais desde a ordem para a ponte percorrer.
var errConversaLonga = errors.New("conversa longa demais desde a ordem")

// errParar encerra a rodada: o T3 não respondeu e as ordens seguintes precisam esperar a sua vez.
var errParar = errors.New("rodada interrompida")

const textoDuvida = "Não foi possível saber se a ordem foi executada. Antes de repetir, confira a conversa no T3: repetir pode executar duas vezes."

// Ponte busca ordens, confere, entrega e devolve a resposta. Registro recebe só o id da ordem e o que aconteceu: nunca o texto,
// o código, o segredo, o token, a resposta nem o endereço do T3.
type Ponte struct {
	Fila      *Fila
	Cofre     Cofre
	Conectar  func(context.Context) (Conversa, error)
	Registro  io.Writer
	Agora     func() time.Time
	Espera    time.Duration // quanto uma rodada aguarda cada resposta
	Intervalo time.Duration // pausa entre esperas
	Ocultar   []string      // valores que nunca podem voltar numa resposta (o token do T3)

	recusas map[string]int // publicações recusadas de ordens que não entram no estado
}

func (p *Ponte) anotar(id, o string) {
	fmt.Fprintf(p.Registro, "%s ordem %s: %s\n", p.Agora().Format(time.RFC3339), id, o)
}

func (p *Ponte) anotarFalha(id string, recusas int) {
	if recusas >= maxRecusas {
		p.anotar(id, "a fila recusou a situação 5 vezes; não será reenviada. Confira a conversa no T3")
		return
	}
	p.anotar(id, "situação não publicada, nova tentativa depois")
}

func marca(id string) string { return "[ponte:" + id + "]" }

func mensagem(o Ordem) string {
	return marca(o.ID) + " Ordem do console do Nitrous, com o código conferido neste computador. " +
		"Publicar, apagar, pagar ou enviar mensagem real continua exigindo confirmação aqui no T3.\n\n" + o.Texto
}

// rodada é o estado de uma passagem pela fila; a conexão com o T3 só é aberta se houver o que fazer.
type rodada struct {
	p  *Ponte
	e  *Estado
	cv Conversa
}

func (r *rodada) conversa(ctx context.Context) (Conversa, error) {
	if r.cv == nil {
		cv, err := r.p.Conectar(ctx)
		if err != nil {
			return nil, err
		}
		r.cv = cv
	}
	return r.cv, nil
}

// Rodar faz uma passagem: termina o que ficou pendente e depois trata as ordens novas, da mais antiga para a mais nova.
func (p *Ponte) Rodar(ctx context.Context) error {
	segredo, err := p.Cofre.Segredo()
	if err != nil {
		return err
	}
	e, err := p.Cofre.Carregar()
	if err != nil {
		return err
	}
	r := &rodada{p: p, e: e}
	defer func() {
		if r.cv != nil {
			_ = r.cv.Close()
		}
	}()

	ids := make([]string, 0, len(e.Ordens))
	podou := false
	for id, reg := range e.Ordens {
		// só sai do estado o que a fila já recebeu: um resultado não publicado nunca é descartado
		if reg.Fase == faseConcluida && reg.Publicada && p.Agora().Sub(reg.Em) > guardaConcluida {
			delete(e.Ordens, id)
			podou = true
			continue
		}
		ids = append(ids, id)
	}
	if podou {
		if err := p.Cofre.Salvar(e); err != nil {
			return err
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := r.continuar(ctx, segredo, id); err != nil {
			return err
		}
	}

	ordens, err := p.Fila.Pendentes(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(ordens, func(a, b Ordem) int { return a.CriadaEm.Compare(b.CriadaEm) })
	for _, o := range ordens {
		o.Texto = strings.ReplaceAll(o.Texto, "\r\n", "\n")
		valido := idValido(o.ID)
		if !valido || e.Ordens[o.ID] != nil {
			// nunca é enviada; um código válido que veio junto é consumido, para não servir em outra ordem
			if passo := PassoDoCodigo(segredo, o, e, p.Agora()); passo > 0 {
				e.UltimoPasso = passo
				if err := p.Cofre.Salvar(e); err != nil {
					return err
				}
			}
			if !valido {
				p.anotar("sem id válido", "ignorada")
			}
			continue
		}
		if err := r.nova(ctx, segredo, o); err != nil {
			if errors.Is(err, errParar) {
				return nil
			}
			return err
		}
	}
	return nil
}

// nova confere e entrega uma ordem nunca vista.
func (r *rodada) nova(ctx context.Context, segredo string, o Ordem) error {
	p, e := r.p, r.e
	passo, rec := Conferir(segredo, o, e, p.Agora())
	if rec != nil {
		if passo > 0 {
			e.UltimoPasso = passo
		}
		if rec.ContaErr {
			e.Erros++
			e.Bloqueada = e.Erros >= maxErros
		}
		p.anotar(o.ID, "não entregue ("+rec.Situacao.Estado+")")
		if !rec.SemGravar {
			return r.concluir(ctx, o.ID, &Registro{Em: p.Agora()}, rec.Situacao)
		}
		if err := p.Cofre.Salvar(e); err != nil {
			return err
		}
		if p.recusas[o.ID] >= maxRecusas {
			return nil
		}
		if err := p.Fila.Publicar(ctx, o.ID, rec.Situacao); err != nil {
			if p.recusas == nil {
				p.recusas = map[string]int{}
			}
			if errors.Is(err, errFilaRecusou) {
				p.recusas[o.ID]++
			}
			p.anotarFalha(o.ID, p.recusas[o.ID])
		}
		return nil
	}
	// sem T3 nada é gravado nem consumido, e as ordens seguintes esperam, para não passar à frente desta
	cv, err := r.conversa(ctx)
	if err != nil {
		p.anotar(o.ID, "T3 indisponível, continua pendente")
		return errParar
	}
	desde, err := cv.Posicao(ctx)
	if err != nil {
		p.anotar(o.ID, "conversa não pôde ser lida, continua pendente")
		return errParar
	}
	reg := &Registro{Fase: faseEnviando, Em: p.Agora(), Desde: desde}
	e.Ordens[o.ID], e.UltimoPasso = reg, passo
	if err := p.Cofre.Salvar(e); err != nil { // sem gravar, não envia
		return err
	}
	run, err := cv.Enviar(ctx, mensagem(o), "ponte-"+o.ID)
	if err != nil {
		p.anotar(o.ID, "envio sem confirmação, conferindo a conversa")
		return r.continuar(ctx, segredo, o.ID)
	}
	reg.Fase, reg.Run = faseEntregue, run
	if err := p.Cofre.Salvar(e); err != nil {
		return err
	}
	p.anotar(o.ID, "entregue")
	return r.continuar(ctx, segredo, o.ID)
}

// continuar leva uma ordem já gravada até o fim, sem nunca reenviar. A dúvida só é publicada quando não há mais como saber.
func (r *rodada) continuar(ctx context.Context, segredo, id string) error {
	p := r.p
	reg := r.e.Ordens[id]
	if reg.Fase == faseConcluida {
		if reg.Publicada || reg.Recusas >= maxRecusas {
			return nil
		}
		return r.concluir(ctx, id, reg, reg.Situacao)
	}
	idade := p.Agora().Sub(reg.Em)
	duvida := func(motivo string) error {
		p.anotar(id, motivo+", não será reenviada")
		return r.concluir(ctx, id, reg, Situacao{Estado: SituacaoIncerta, Texto: textoDuvida})
	}
	aguardar := func(motivo string) error {
		if idade > validade {
			return duvida("prazo de 12 horas esgotado")
		}
		p.anotar(id, motivo+", aguardando")
		return nil
	}
	if reg.Fase == faseEntregue {
		if err := r.avisarEntrega(ctx, id, reg); err != nil {
			return err
		}
	}
	cv, err := r.conversa(ctx)
	if err != nil {
		return aguardar("T3 indisponível")
	}
	if reg.Run == "" {
		run, achou, err := cv.Achar(ctx, reg.Desde, marca(id))
		switch {
		case errors.Is(err, errConversaLonga):
			return duvida("conversa longa demais")
		case err != nil:
			return aguardar("conversa não pôde ser lida")
		case !achou && reg.Fase == faseEnviando && idade > prazoConfirmacao:
			return duvida("envio não confirmado")
		case !achou:
			return aguardar("mensagem ainda não apareceu na conversa")
		}
		reg.Fase, reg.Run = faseEntregue, run
		if err := p.Cofre.Salvar(r.e); err != nil {
			return err
		}
		if err := r.avisarEntrega(ctx, id, reg); err != nil {
			return err
		}
		if run == "" {
			return aguardar("execução ainda não iniciada")
		}
	}
	fim := p.Agora().Add(p.Espera)
	for {
		situacao, terminou, err := cv.Aguardar(ctx, reg.Run)
		if err != nil {
			return aguardar("sem resposta do T3")
		}
		if terminou {
			texto, err := cv.Resposta(ctx, reg.Desde, reg.Run)
			if errors.Is(err, errConversaLonga) {
				return duvida("conversa longa demais")
			}
			if err != nil {
				return aguardar("resposta não pôde ser lida")
			}
			s := Situacao{Estado: SituacaoRespondida, Texto: cortar(p.limpar(segredo, texto), tetoResposta)}
			if situacao != "completed" {
				s = Situacao{Estado: SituacaoIncerta, Texto: "A execução no T3 não terminou normalmente. Confira a conversa antes de repetir."}
			}
			p.anotar(id, s.Estado)
			return r.concluir(ctx, id, reg, s)
		}
		if !p.Agora().Before(fim) {
			return aguardar("resposta ainda não terminou")
		}
		if err := espera.Dormir(ctx, p.Intervalo); err != nil {
			return err
		}
	}
}

// avisarEntrega publica «entregue» uma vez.
func (r *rodada) avisarEntrega(ctx context.Context, id string, reg *Registro) error {
	if reg.AvisoEntregue || r.p.Fila.Publicar(ctx, id, Situacao{Estado: SituacaoEntregue}) != nil {
		return nil
	}
	reg.AvisoEntregue = true
	return r.p.Cofre.Salvar(r.e)
}

// limpar tira da resposta os segredos conhecidos e dados pessoais antes de ela sair do computador. Não é garantia: um agente com
// acesso total pode escrever qualquer coisa.
func (p *Ponte) limpar(segredo, texto string) string {
	for _, v := range append([]string{segredo}, p.Ocultar...) {
		if v != "" {
			texto = strings.ReplaceAll(texto, v, "[oculto]")
		}
	}
	return observ.RedigirPII(texto, func(tipo string) string { return "[" + tipo + "]" })
}

// concluir grava o desfecho antes de publicar: se a fila estiver fora, a publicação é repetida na rodada seguinte.
func (r *rodada) concluir(ctx context.Context, id string, reg *Registro, s Situacao) error {
	reg.Fase, reg.Situacao = faseConcluida, s
	r.e.Ordens[id] = reg
	if err := r.p.Cofre.Salvar(r.e); err != nil {
		return err
	}
	if err := r.p.Fila.Publicar(ctx, id, s); err != nil {
		if errors.Is(err, errFilaRecusou) {
			reg.Recusas++
		}
		r.p.anotarFalha(id, reg.Recusas)
		return r.p.Cofre.Salvar(r.e) // o resultado fica guardado, publicado ou não
	}
	reg.Publicada, reg.Situacao.Texto = true, "" // a resposta não fica guardada depois de publicada
	return r.p.Cofre.Salvar(r.e)
}

func cortar(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	if c := []rune(s); len(c) > max {
		return string(c[:max])
	}
	return s
}

// Servir repete as rodadas até o contexto acabar.
func (p *Ponte) Servir(ctx context.Context, cada time.Duration) error {
	for {
		if err := p.Rodar(ctx); err != nil && !errors.Is(err, context.Canceled) {
			fmt.Fprintf(p.Registro, "%s rodada interrompida: %v\n", p.Agora().Format(time.RFC3339), err)
		}
		if err := espera.Dormir(ctx, cada); err != nil {
			return nil
		}
	}
}
