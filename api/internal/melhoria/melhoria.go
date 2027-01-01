// Package melhoria é o MEL-03: o dono do produto manda «ideia: …» (ou «bug: …») ao número de WhatsApp da plataforma e a mensagem vira uma
// issue no GitHub (caixa única de melhorias; etiquetas `ideia` e `bug`). É uma extensão do atendente do WA-02: o atendente só chama
// Tentar antes do fluxo normal, e quem não é dono do produto segue para o Assistente como sempre.
//
// Garantias: só dono (NITROUS_ADMIN_PRODUTO_EMAILS, celular confirmado e fora da carência); token fino do GitHub só de issues daquele
// repositório, lido de NITROUS_GITHUB_ISSUES_TOKEN e nunca registrado em log; limite de criações por hora; mesma mensagem em 10 minutos
// não cria outra issue; texto sem dados pessoais, segredos nem menções (@) antes de sair daqui. Imagens não são anexadas: a API do GitHub
// não aceita anexo em issue, e a mensagem sem texto nem chega até aqui (o atendente só entende texto).
package melhoria

import (
	"context"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/platform/whatsapp"
)

// GitHub cria issues. O cliente real é ClienteGitHub; os testes usam um falso.
type GitHub interface {
	CriarIssue(ctx context.Context, titulo, corpo string, etiquetas []string) (numero int, err error)
}

// Dono diz se o número (E.164) é de quem administra o produto.
type Dono interface {
	DonoDoProdutoPorCelular(ctx context.Context, e164 string) (bool, error)
}

const (
	MsgSemToken   = "Configuração pendente: o token do GitHub para as ideias ainda não foi configurado no servidor."
	MsgFalha      = "Não foi possível criar a issue. Tente novamente em instantes."
	MsgVazia      = "Informe o texto depois de «ideia:» ou «bug:»."
	MsgLimite     = "Limite de ideias por hora atingido. Tente mais tarde."
	janelaDedupe  = 10 * time.Minute
	maxTitulo     = 80
	maxCorpo      = 4000
	limitePorHora = 10
)

type Service struct {
	gh    GitHub // nil = token ausente
	dono  Dono
	repo  string
	Agora func() time.Time

	lim *limite.Limitador

	mu     sync.Mutex
	vistos map[string]visto
}

type visto struct {
	numero int
	em     time.Time
}

// New: gh nil (sem token) mantém o recurso ligado, mas responde «configuração pendente» ao dono.
func New(gh GitHub, dono Dono, repo string) *Service {
	return &Service{gh: gh, dono: dono, repo: repo, Agora: time.Now, lim: limite.NovoLimitador(limitePorHora, time.Hour), vistos: map[string]visto{}}
}

var prefixo = regexp.MustCompile(`(?is)^\s*(ideia|bug)\s*:\s*(.*)$`)

// Tentar trata a mensagem se ela começa com «ideia:» ou «bug:» E vem do dono do produto. tratado=false: siga o fluxo normal do atendente
// (não é pedido de melhoria, ou quem escreveu não é o dono, sem nenhuma pista na resposta).
func (s *Service) Tentar(ctx context.Context, numero, texto string) (resposta string, tratado bool) {
	if s == nil {
		return "", false
	}
	m := prefixo.FindStringSubmatch(texto)
	if m == nil {
		return "", false
	}
	if ok, err := s.dono.DonoDoProdutoPorCelular(ctx, numero); err != nil {
		slog.ErrorContext(ctx, "melhoria whatsapp: falha ao conferir o dono", "numero", whatsapp.Mascarar(numero), "erro", err.Error())
		return "", false
	} else if !ok {
		return "", false
	}
	tipo := strings.ToLower(m[1])
	conteudo := strings.TrimSpace(m[2])
	if conteudo == "" {
		return MsgVazia, true
	}
	if s.gh == nil {
		slog.WarnContext(ctx, "melhoria whatsapp: NITROUS_GITHUB_ISSUES_TOKEN ausente; a issue não foi criada")
		return MsgSemToken, true
	}
	limpo := Sanitizar(conteudo)
	chave := tipo + "|" + hash(limpo)
	agora := s.Agora()
	s.mu.Lock()
	for k, v := range s.vistos {
		if agora.Sub(v.em) > janelaDedupe {
			delete(s.vistos, k)
		}
	}
	if v, ok := s.vistos[chave]; ok {
		s.mu.Unlock()
		return "Registrado há pouco: issue #" + strconv.Itoa(v.numero) + " em " + s.repo + ".", true
	}
	s.mu.Unlock()
	if _, ok := s.lim.Permitir("criar"); !ok {
		return MsgLimite, true
	}
	titulo, corpo := montar(tipo, limpo)
	n, err := s.gh.CriarIssue(ctx, titulo, corpo, []string{tipo})
	if err != nil {
		slog.WarnContext(ctx, "melhoria whatsapp: o GitHub recusou a issue", "erro", err.Error())
		return MsgFalha, true
	}
	s.mu.Lock()
	s.vistos[chave] = visto{numero: n, em: agora}
	s.mu.Unlock()
	rotulo := "Ideia registrada"
	if tipo == "bug" {
		rotulo = "Bug registrado"
	}
	return rotulo + ": issue #" + strconv.Itoa(n) + " em " + s.repo + ".", true
}

func montar(tipo, limpo string) (titulo, corpo string) {
	primeira, _, _ := strings.Cut(limpo, "\n")
	titulo = recortar(strings.TrimSpace(primeira), maxTitulo)
	if titulo == "" {
		titulo = "(sem título)"
	}
	corpo = recortar(limpo, maxCorpo) + "\n\n---\n_Enviado pelo dono do produto pelo WhatsApp (MEL-03). Tipo: " + tipo + ". Imagens não são anexadas._"
	return titulo, corpo
}

// recortar corta com «…» em no máximo n runas.
func recortar(s string, n int) string { return texto.Reticencias(s, n) }

func hash(s string) string {
	return token.HashHex(strings.ToLower(texto.Espacos(s)))
}
