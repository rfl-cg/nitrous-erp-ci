package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// ---------- Regra «Erro novo no Sentry abre issue» (CD-47): desligada por padrão ----------

// chaveRegraSentry, em plataforma_config, guarda desde quando a regra está ligada (vazio = desligada): só erro novo, visto pela
// primeira vez depois disso, abre issue.
const (
	chaveRegraSentry   = "issues_sentry_desde"
	issuesAutomaticasH = 5
	prazoRegra         = 30 * time.Second // a regra divide a rotina com os avisos ao dono
)

type IssuesRegrasEntrada struct {
	SentryAbreIssue bool   `json:"sentry_abre_issue"`
	Motivo          string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) regrasDeIssues(ctx context.Context, tx pgx.Tx) (IssuesRegras, error) {
	cfgs, err := s.configs(ctx, tx)
	if err != nil {
		return IssuesRegras{}, err
	}
	return IssuesRegras{SentryAbreIssue: cfgs[chaveRegraSentry] != "", SentryConfigurado: len(s.faltando(s.projetosSentry())) == 0}, nil
}

func (s *Service) SalvarRegrasDeIssues(ctx context.Context, in IssuesRegrasEntrada) (IssuesRegras, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IssuesRegras{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return IssuesRegras{}, err
	}
	var out IssuesRegras
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := s.regrasDeIssues(ctx, tx)
		if err != nil {
			return err
		}
		out = antes
		out.SentryAbreIssue = in.SentryAbreIssue
		valor := ""
		if in.SentryAbreIssue {
			valor = s.Now().UTC().Format(time.RFC3339)
		}
		// ligar de novo o que já está ligado não muda o «desde quando»
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2) ON CONFLICT (chave) DO UPDATE
			SET valor = CASE WHEN plataforma_config.valor <> '' AND EXCLUDED.valor <> '' THEN plataforma_config.valor ELSE EXCLUDED.valor END,
			atualizado_em = now()`, chaveRegraSentry, valor); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "config.issues", AlvoTipo: "config", AlvoNome: "issues", Motivo: motivo,
			Dados: map[string]any{"antes": antes.SentryAbreIssue, "depois": in.SentryAbreIssue}})
	})
	if err != nil {
		return IssuesRegras{}, err
	}
	return out, nil
}

// abrirIssuesDoSentry roda na rotina de alertas (resumo.go), no mesmo passo dela. Desligada, não lê nada de fora.
func (s *Service) abrirIssuesDoSentry(ctx context.Context) error {
	if !s.gh.console.Configurado() || len(s.faltando(s.projetosSentry())) > 0 {
		return nil
	}
	var valor string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		cfgs, err := s.configs(ctx, tx)
		valor = cfgs[chaveRegraSentry]
		return err
	})
	desde, errData := time.Parse(time.RFC3339, valor)
	if err != nil || errData != nil {
		return err // desligada (vazio) ou sem leitura do banco
	}
	agora := s.Now()
	s.mu.Lock()
	cedo := !s.gh.regraEm.IsZero() && agora.Sub(s.gh.regraEm) < passoAlertas
	if !cedo {
		s.gh.regraEm = agora
	}
	s.mu.Unlock()
	if cedo {
		return nil
	}
	type novo struct {
		projeto string
		i       issueSentry
	}
	var novos []novo
	for _, p := range s.projetosSentry() {
		c := s.lerSentry(ctx, p)
		if !c.ok {
			continue
		}
		for _, i := range c.dados {
			if avisavel(i) && i.FirstSeen.After(desde) {
				novos = append(novos, novo{p, i})
			}
		}
	}
	slices.SortStableFunc(novos, func(a, b novo) int { return a.i.FirstSeen.Compare(b.i.FirstSeen) })
	// as que já têm issue saem de uma vez, sem uma transação por problema a cada rodada
	feitas := map[string]bool{}
	chaves := make([]string, len(novos))
	for k, n := range novos {
		chaves[k] = n.i.ShortID
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave FROM plataforma_issues_vinculos WHERE origem = 'sentry' AND numero IS NOT NULL AND chave = ANY($1)`, chaves)
		if err != nil {
			return err
		}
		lidas, err := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, c := range lidas {
			feitas[c] = true
		}
		return err
	}); err != nil {
		return err
	}
	prazo := time.Now().Add(prazoRegra)
	for _, n := range novos {
		if feitas[n.i.ShortID] {
			continue
		}
		if time.Now().After(prazo) {
			return nil // GitHub lento: o resto entra na próxima rodada
		}
		// título: o mesmo do aviso por e-mail (tela ou servidor, local e código), sem o texto do erro, que pode citar pessoas
		_, err := s.abrirIssue(ctx, pedidoDeIssue{origem: "sentry", chave: n.i.ShortID, titulo: avisoDoProblema(n.projeto, n.i).Titulo,
			corpo: corpoDoSentry("Aberta automaticamente pelo console: erro novo no Sentry.", n.projeto, n.i), link: linkDoSentry(n.i), etiquetas: []string{"bug", "sentry"}, tetoHora: issuesAutomaticasH})
		switch {
		case errors.Is(err, errTetoIssues), errors.Is(err, errIssueLimite):
			return nil // o resto entra nas próximas rodadas
		case errors.Is(err, errIssueEmAndamento):
			continue
		case err != nil:
			slog.WarnContext(ctx, "console: issue do Sentry", "err", err) // um problema recusado não segura os seguintes
		}
	}
	return nil
}

// linkDoSentry é o endereço do problema, sem parâmetros; vazio quando não é https.
func linkDoSentry(i issueSentry) string {
	link := consultaNaURL.ReplaceAllString(texto.UmaLinha(i.Permalink), "")
	if !rede.EhHTTPS(link) {
		return ""
	}
	return "- Sentry: " + link
}

// corpoDoSentry: só dados do problema (nada do texto do erro, de empresas ou de pessoas).
func corpoDoSentry(abertura, projeto string, i issueSentry) string {
	linhas := []string{abertura, "",
		"- Código: " + texto.UmaLinha(i.ShortID),
		"- Projeto: " + limparSentry(projeto, 60),
		"- Local: " + limparSentry(i.Culprit, 100),
		"- Ocorrências: " + limparSentry(i.Count, 20),
	}
	if !i.FirstSeen.IsZero() {
		linhas = append(linhas, "- Primeira ocorrência: "+br.DataHoraBREm(i.FirstSeen))
	}
	return strings.Join(linhas, "\n")
}
