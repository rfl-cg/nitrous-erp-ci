package atendente

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/conversa"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/whatsapp"
)

// CO-04: a conversa que opera o ERP (CO-01/CO-02) pelo WhatsApp, para a equipe verificada do WA-02. É o MESMO service da conversa do app
// (conversa.Service.Executar): mesmo pedido vivo, mesmas propostas, mesmas permissões, alçadas e teto. Aqui só mudam a entrada (texto, número
// de uma lista ou nota de voz) e a saída (cartões em texto). Confirmar é sempre a palavra «confirmo» dita pela pessoa; nada grava sozinho.
// Estado do canal (lista numerada e áudio esperando conferência) fica em memória, com uma só cópia da API (decisão do Rafael, 01/12/2026).

const (
	validadeMenu  = 30 * time.Minute
	validadeAudio = 5 * time.Minute
	maxAudioSeg   = 60
	maxAudioBytes = 4 << 20
	maxItensLista = 8
)

const (
	msgAudioLongo   = "Envie um áudio de até 60 segundos."
	msgAudioVazio   = "Não foi possível compreender o áudio. Envie o áudio novamente ou a mensagem por escrito."
	msgAudioDescart = "Descartado. Nada foi feito."
)

// chavePessoa identifica a pessoa na empresa: o mesmo usuário em duas empresas não compartilha lista nem áudio.
type chavePessoa struct{ tenant, user uuid.UUID }

func chaveDe(c candidato) chavePessoa { return chavePessoa{c.TenantID, c.UserID} }

// varrerLocked apaga lista e áudio vencidos (chamar com s.mu travado): a transcrição não fica na memória além dos 5 minutos.
func (s *Service) varrerLocked() {
	agora := s.Agora()
	for k, m := range s.menus {
		if agora.After(m.expira) {
			delete(s.menus, k)
		}
	}
	for k, a := range s.audios {
		if agora.After(a.expira) {
			delete(s.audios, k)
		}
	}
	hoje := br.DiaEmBrasilia(agora).Format("2006-01-02")
	for k, d := range s.recusasDia {
		if d != hoje {
			delete(s.recusasDia, k)
		}
	}
}

// Varrer é a limpeza periódica (e dos testes).
func (s *Service) Varrer() {
	s.mu.Lock()
	s.varrerLocked()
	s.mu.Unlock()
}

type menuConversa struct {
	toques []conversa.Toque
	expira time.Time
}

type audioPendente struct {
	texto  string
	expira time.Time
}

// ComConversa liga o atendente à conversa que opera o ERP. Sem isto, só o Assistente (WA-02) responde.
func (s *Service) ComConversa(c *conversa.Service) *Service {
	s.conv = c
	return s
}

// Iniciar liga a limpeza periódica do estado do canal (lista numerada e áudio esperando «OK»): o que venceu sai da memória mesmo sem
// nova mensagem. É o laço único de platform/jobs; cmd/nitrous o coloca no grupo do desligamento.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Iniciar(ctx, time.Minute, "atendente: limpeza do estado da conversa", func(context.Context) error {
		s.Varrer()
		return nil
	})
}

// ---------- áudio: transcreve, mostra o texto e só executa depois do «OK» ----------

// turnoAudio baixa a nota de voz, transcreve pelo provedor do servidor (dentro do teto diário) e devolve o texto para conferência.
// O áudio fica só na memória desta chamada.
func (s *Service) turnoAudio(ctx context.Context, c candidato, m Recebida) resultadoTurno {
	bx, ok := s.prov.(whatsapp.BaixadorMidia)
	if s.conv == nil || !ok {
		return resultadoTurno{tipo: "recusa", resposta: msgSoTexto}
	}
	seg := m.AudioSeg
	if seg < 1 {
		seg = 1
	}
	if seg > maxAudioSeg {
		return resultadoTurno{tipo: "recusa", resposta: msgAudioLongo}
	}
	audio, err := bx.BaixarAudio(ctx, m.ID, maxAudioBytes)
	if err != nil {
		return resultadoTurno{tipo: "erro", resposta: msgIndisponivel}
	}
	out, err := s.conv.Transcrever(ctx, audio, "", seg*1000)
	if err != nil {
		if e, ok := apperr.As(err); ok {
			switch {
			case e.Code == iagasto.CodigoTeto:
				return resultadoTurno{tipo: "teto", resposta: msgTeto}
			case e.Code == iagasto.CodigoTetoPlataforma:
				return resultadoTurno{tipo: "teto", resposta: limpa(e.Msg)}
			case e.Code == "stt_desligado":
				return resultadoTurno{tipo: "recusa", resposta: msgSoTexto}
			case e.Code == "canal_ia_fora_do_perfil":
				return resultadoTurno{tipo: "recusa", resposta: limpa(e.Msg)}
			case e.Kind == apperr.KindForbidden:
				return resultadoTurno{tipo: "recusa", resposta: "O seu grupo de acesso não usa o Assistente. Solicite o acesso a quem administra o Nitrous."}
			case e.Kind == apperr.KindTooManyRequests:
				return resultadoTurno{tipo: "recusa", resposta: "Muitos áudios em sequência. Aguarde um minuto e tente novamente."}
			}
			return resultadoTurno{tipo: "erro", resposta: limpa(e.Msg)}
		}
		return resultadoTurno{tipo: "erro", resposta: msgIndisponivel}
	}
	texto := strings.TrimSpace(out.Texto)
	if texto == "" {
		return resultadoTurno{tipo: "recusa", resposta: msgAudioVazio}
	}
	s.mu.Lock()
	s.varrerLocked()
	s.audios[chaveDe(c)] = &audioPendente{texto: texto, expira: s.Agora().Add(validadeAudio)}
	s.mu.Unlock()
	return resultadoTurno{tipo: "consulta", resposta: "Ouvi: «" + limpa(texto) + "»\nResponda *OK* para executar, *NÃO* para descartar, ou envie a correção."}
}

// confereAudio trata a resposta à conferência do áudio. Devolve o texto a executar (OK), ou uma resposta pronta (descartar), ou nada
// (a mensagem é um texto novo: o áudio esperando é largado).
func (s *Service) confereAudio(uid chavePessoa, texto string) (executar string, resposta string, tratou bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.varrerLocked()
	a := s.audios[uid]
	if a == nil {
		return "", "", false
	}
	delete(s.audios, uid)
	if s.Agora().After(a.expira) {
		return "", "", false
	}
	switch normaliza(texto) {
	case "ok", "executar", "pode executar", "executa":
		return a.texto, "", true
	case "nao", "n", "cancelar", "cancela", "descartar", "descarta":
		return "", msgAudioDescart, true
	}
	return "", "", false
}

// ---------- a conversa ----------

// tentarConversa roda a frase (ou o número escolhido numa lista) na conversa que opera o ERP. ok=false: não era um comando dela
// (ou a pessoa não tem a permissão): a mensagem segue para o Assistente.
func (s *Service) tentarConversa(ctx context.Context, c candidato, texto string) (resultadoTurno, bool) {
	if s.conv == nil {
		return resultadoTurno{}, false
	}
	in := conversa.ComandoInput{}
	pelaLista := false
	if n, err := strconv.Atoi(normaliza(texto)); err == nil && n >= 1 {
		s.mu.Lock()
		s.varrerLocked()
		mn := s.menus[chaveDe(c)]
		if mn != nil && n <= len(mn.toques) {
			t := mn.toques[n-1]
			in.Toque = &t
			pelaLista = true
		}
		s.mu.Unlock()
		if !pelaLista {
			return resultadoTurno{}, false
		}
	}
	if !pelaLista {
		if r := []rune(texto); len(r) > 500 {
			texto = string(r[:500])
		}
		in.Texto = texto
		// com um pedido em andamento a IA pode traduzir a frase (uma chamada, no teto); a conversa nunca deixa a IA confirmar
		if est, err := s.conv.Estado(ctx); err == nil && est.Pedido.Aberto {
			in.UsarIA = true
		}
	}
	out, err := s.conv.Executar(ctx, in)
	if err != nil {
		e, ok := apperr.As(err)
		switch {
		case !ok:
			return resultadoTurno{}, false
		case e.Code == iagasto.CodigoTeto:
			return resultadoTurno{tipo: "teto", resposta: msgTeto}, true
		case e.Code == iagasto.CodigoTetoPlataforma:
			return resultadoTurno{tipo: "teto", resposta: limpa(e.Msg)}, true
		case e.Kind == apperr.KindForbidden && !pelaLista:
			return resultadoTurno{}, false // sem permissão de vender: o Assistente responde
		}
		return resultadoTurno{tipo: "recusa", resposta: limpa(e.Msg)}, true
	}
	if !out.Entendido {
		return resultadoTurno{}, false
	}
	corpo, toques := cartoesEmTextoConversa(out, s.cfg.URLApp)
	s.mu.Lock()
	s.varrerLocked()
	if len(toques) > 0 {
		s.menus[chaveDe(c)] = &menuConversa{toques: toques, expira: s.Agora().Add(validadeMenu)}
	} else if pelaLista {
		delete(s.menus, chaveDe(c))
	}
	s.mu.Unlock()
	return resultadoTurno{tipo: "consulta", resposta: corpo}, true
}

// cartoesEmTextoConversa escreve a resposta da conversa como texto de WhatsApp e devolve os toques das listas numeradas. Nomes de produto
// e de cliente são DADO: passam por limpa (sem quebra de linha que abra «comando» novo).
func cartoesEmTextoConversa(out conversa.ComandoOutput, urlApp string) (string, []conversa.Toque) {
	var partes []string
	var toques []conversa.Toque
	if m := strings.TrimSpace(out.Mensagem); m != "" {
		partes = append(partes, limpa(m))
	}
	lista := func(rotulos []string, t func(i int) conversa.Toque) string {
		var b strings.Builder
		for i, r := range rotulos {
			if len(toques) >= maxItensLista {
				break
			}
			toques = append(toques, t(i))
			b.WriteString(strconv.Itoa(len(toques)) + ") " + r + "\n")
		}
		return strings.TrimSpace(b.String())
	}
	link := func(l string) string {
		if l == "" || urlApp == "" {
			return ""
		}
		return "\n" + strings.TrimRight(urlApp, "/") + l
	}
	for _, c := range out.Cartoes {
		var b strings.Builder
		if c.Titulo != "" {
			b.WriteString("*" + limpa(c.Titulo) + "*\n")
		}
		if c.Texto != "" {
			b.WriteString(limpa(c.Texto) + "\n")
		}
		switch c.Tipo {
		case conversa.TipoProdutos:
			var rot []string
			for _, p := range c.Produtos {
				r := limpa(p.Nome) + " - " + p.Preco + " (estoque " + limpa(p.Estoque) + ")"
				if p.SemEstoque {
					r += " SEM ESTOQUE"
				}
				rot = append(rot, r)
			}
			b.WriteString(lista(rot, func(i int) conversa.Toque {
				id := c.Produtos[i].ItemID
				return conversa.Toque{Tipo: "adicionar", ItemID: &id}
			}))
			b.WriteString("\nResponda o número para adicionar 1 unidade, ou informe a quantidade (ex.: «duas do 1»).")
		case conversa.TipoEscolha:
			var rot []string
			for _, o := range c.Opcoes {
				r := limpa(o.Rotulo)
				if o.Detalhe != "" {
					r += " - " + limpa(o.Detalhe)
				}
				rot = append(rot, r)
			}
			b.WriteString(lista(rot, func(i int) conversa.Toque {
				o := c.Opcoes[i]
				if o.Dados != "" {
					return conversa.Toque{Tipo: "modulo_escolher", OpcaoID: o.ID, Dados: o.Dados}
				}
				return conversa.Toque{Tipo: "escolher", OpcaoID: o.ID}
			}))
			b.WriteString("\nResponda o número da opção.")
		case conversa.TipoCarrinho, conversa.TipoResumo:
			for _, l := range c.Linhas {
				b.WriteString("- " + br.Quantidade(l.Quantidade) + " " + limpa(l.Unidade) + " " + limpa(l.Nome) + ": " + l.Subtotal + "\n")
			}
			if c.Total != "" {
				b.WriteString("Total: " + c.Total)
			}
		case conversa.TipoCliente:
			if cl := c.Cliente; cl != nil {
				b.WriteString("Cliente: " + limpa(cl.Nome) + "\n")
				if cl.SaldoAberto != "" {
					b.WriteString("Saldo em aberto: " + cl.SaldoAberto + "\n")
				}
				if cl.UltimoPedido != "" {
					b.WriteString("Último pedido: " + limpa(cl.UltimoPedido) + "\n")
				}
				for _, h := range cl.CostumaLevar {
					b.WriteString("- compras recorrentes: " + limpa(h.Nome) + "\n")
				}
			}
		case conversa.TipoCondicoes:
			if cd := c.Condicoes; cd != nil {
				b.WriteString("Condição: " + limpa(cd.Atual) + "\n")
				for _, p := range cd.Parcelas {
					b.WriteString("- Parcela " + strconv.Itoa(p.Numero) + ": " + p.Valor + " em " + p.Vencimento + "\n")
				}
				if cd.AvisoAlcada != "" {
					b.WriteString("Atenção: " + limpa(cd.AvisoAlcada) + "\n")
				}
			}
		case conversa.TipoConfirmacao:
			b.WriteString("Para gerar o orçamento, responda *CONFIRMO*. Para cancelar, *CANCELA*.")
		case conversa.TipoSucesso:
			b.WriteString(strings.TrimSpace(link(c.Link)))
			if c.PassoID != "" {
				b.WriteString("\nSe foi engano, responda *DESFAZ*.")
			}
		case conversa.TipoAcao:
			if a := c.Acao; a != nil {
				for _, l := range a.Linhas {
					b.WriteString("- " + limpa(l.Rotulo) + ": " + limpa(l.Valor) + "\n")
				}
				for _, av := range a.Avisos {
					b.WriteString("Atenção: " + limpa(av) + "\n")
				}
				if a.Estado == "proposta" {
					b.WriteString("Nada foi gravado. Responda *CONFIRMO* para executar ou *CANCELA* para descartar.")
				}
			}
		}
		if t := strings.TrimSpace(b.String()); t != "" {
			partes = append(partes, t)
		}
	}
	if len(partes) == 0 {
		return "Feito.", toques
	}
	return strings.Join(partes, "\n\n"), toques
}
