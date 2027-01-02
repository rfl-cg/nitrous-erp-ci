package plataforma

// A conferência diária das versões (CD-24). Cada processo da API a chama de hora em hora; o banco reserva uma execução por dia entre as
// réplicas, refaz quando o sistema publicado tem outros componentes e tenta de novo, com espera crescente, a que falhou ou foi interrompida.
// Fonte que falha mantém as linhas que já tinha, com a data real delas.

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/token"
)

const (
	entreConferencias  = 23 * time.Hour
	prazoConferencia   = 10 * time.Minute
	consultasJuntas    = 4
	maxDetalhesDeFalha = 200
	// a rotina passa de hora em hora: a folga evita perder a passagem por segundos. Dobra a cada tentativa.
	esperaNovaTentativa = 50 * time.Minute
	maxNovasTentativas  = 3
)

var nomesDasFontes = []struct{ chave, nome string }{
	{"inventario", "Lista de componentes"}, {"modulos_go", "Bibliotecas do servidor"}, {"npm", "Bibliotecas da interface"},
	{"golang", "Versões do Go"}, {"postgres", "Versões do PostgreSQL"}, {"osv", "Falhas de segurança conhecidas"},
}

type estadoFonte struct {
	Disponivel   bool       `json:"disponivel"`
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty"`
	EsperarAte   time.Time  `json:"esperar_ate"`
}

func lerEstadoDasFontes(ctx context.Context, tx pgx.Tx) (map[string]estadoFonte, error) {
	out := map[string]estadoFonte{}
	var v string
	err := tx.QueryRow(ctx, `SELECT valor FROM plataforma_config WHERE chave = $1`, chaveVersoesFontes).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		slog.WarnContext(ctx, "console: estado das fontes de versão ilegível", "err", err)
		return map[string]estadoFonte{}, nil
	}
	return out, nil
}

type componenteEmUso struct{ eco, nome, versao, area string }

// componentes junta o inventário do build, o Go do binário e o PostgreSQL em uso. O mesmo pacote em versões diferentes fica com a mais antiga.
func (s *Service) componentes(ctx context.Context) (lista []componenteEmUso, comInventario bool, err error) {
	var arq struct {
		Componentes []struct {
			Ecossistema string `json:"ecossistema"`
			Nome        string `json:"nome"`
			Versao      string `json:"versao"`
		} `json:"componentes"`
	}
	if caminho := s.arquivoInventario(); caminho != "" {
		f, err := os.Open(caminho)
		switch {
		case err == nil:
			e := rede.LerJSON(f, maxRespostaVersoes, &arq)
			f.Close()
			if e != nil {
				slog.WarnContext(ctx, "console: inventário de componentes ilegível", "err", e)
			} else {
				comInventario = true
			}
		case !errors.Is(err, fs.ErrNotExist):
			slog.WarnContext(ctx, "console: inventário de componentes", "err", err)
		}
	}
	em := map[[2]string]int{}
	juntarUm := func(c componenteEmUso) {
		k := [2]string{c.eco, c.nome}
		if i, ok := em[k]; ok {
			if maisNova(lista[i].versao, c.versao) {
				lista[i].versao = c.versao
			}
			return
		}
		em[k] = len(lista)
		lista = append(lista, c)
	}
	for _, c := range arq.Componentes {
		area := map[string]string{"go": "servidor", "npm": "interface"}[c.Ecossistema]
		if area == "" || c.Nome == "" || c.Versao == "" || len(c.Nome) > 214 || strings.Contains(c.Nome, "..") {
			continue
		}
		juntarUm(componenteEmUso{c.Ecossistema, c.Nome, c.Versao, area})
	}
	if v, ok := strings.CutPrefix(runtime.Version(), "go"); ok {
		v, _, _ = strings.Cut(v, " ")
		juntarUm(componenteEmUso{"go", "stdlib", v, "servidor"})
	}
	var pg string
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, `SHOW server_version`).Scan(&pg) }); err != nil {
		return nil, false, err
	}
	pg, _, _ = strings.Cut(pg, " ")
	juntarUm(componenteEmUso{"postgres", "PostgreSQL", pg, "servidor"})
	return lista, comInventario, nil
}

// estadoRodada é a última conferência, guardada em plataforma_config.
type estadoRodada struct {
	Componentes string    `json:"componentes"` // resumo do que estava em uso: publicação com outras versões refaz a conferência
	Iniciada    time.Time `json:"iniciada"`
	Completa    bool      `json:"completa"` // false = falhou, foi interrompida ou ainda está em curso
	Tentativas  int       `json:"tentativas"`
	Gravada     time.Time `json:"gravada"`  // instante dos resultados gravados por último
	EmCurso     bool      `json:"em_curso"` // reservada e ainda sem resultado: outra réplica não começa por cima
}

// proxima diz se cabe uma conferência agora e, se couber, devolve o estado já com ela reservada.
func (r estadoRodada) proxima(agora time.Time, componentes string) (estadoRodada, bool) {
	desde := agora.Sub(r.Iniciada)
	// réplicas com componentes diferentes (publicação em andamento) não conferem ao mesmo tempo; passado o prazo, a reserva caducou
	if r.EmCurso && !r.Completa && desde < prazoConferencia {
		return r, false
	}
	switch {
	case r.Componentes != componentes || desde >= entreConferencias:
		r.Tentativas = 0
	case !r.Completa && r.Tentativas < maxNovasTentativas && desde >= esperaNovaTentativa<<r.Tentativas:
		r.Tentativas++
	default:
		return r, false
	}
	r.Componentes, r.Iniciada, r.Completa, r.EmCurso = componentes, agora, false, true
	return r, true
}

const (
	sqlLerRodada    = `SELECT valor FROM plataforma_config WHERE chave = $1`
	sqlTravarRodada = `SELECT valor FROM plataforma_config WHERE chave = $1 FOR UPDATE`
)

// lerRodada lê o estado com sqlLerRodada ou, para reservar e gravar, com sqlTravarRodada.
func lerRodada(ctx context.Context, tx pgx.Tx, consulta string) (r estadoRodada, err error) {
	var v string
	err = tx.QueryRow(ctx, consulta, chaveVersoesRodada).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(v), &r); err != nil {
		slog.WarnContext(ctx, "console: estado da conferência de versões ilegível", "err", err)
		return estadoRodada{}, nil
	}
	return r, nil
}

func gravarRodada(ctx context.Context, tx pgx.Tx, r estadoRodada) error {
	v, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE plataforma_config SET valor = $2, atualizado_em = now() WHERE chave = $1`, chaveVersoesRodada, string(v))
	return err
}

// reservarConferencia diz se esta réplica confere agora.
func (s *Service) reservarConferencia(ctx context.Context, componentes string) (bool, error) {
	agora := s.Now().UTC()
	var sim bool
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, '{}') ON CONFLICT (chave) DO NOTHING`, chaveVersoesRodada); err != nil {
			return err
		}
		r, err := lerRodada(ctx, tx, sqlTravarRodada)
		if err != nil {
			return err
		}
		if r, sim = r.proxima(agora, componentes); !sim {
			return nil
		}
		return gravarRodada(ctx, tx, r)
	})
	return sim, err
}

func resumoDosComponentes(lista []componenteEmUso) string {
	var b strings.Builder
	for _, c := range lista {
		b.WriteString(c.eco + " " + c.nome + " " + c.versao + "\n")
	}
	return token.HashHex(b.String())
}

// emParalelo roda as tarefas com no máximo consultasJuntas de cada vez.
func emParalelo(ctx context.Context, tarefas []func()) {
	var wg sync.WaitGroup
	vagas := make(chan struct{}, consultasJuntas)
	for _, t := range tarefas {
		vagas <- struct{}{}
		wg.Add(1)
		jobs.Go(ctx, "console: consulta de versões", func() {
			defer wg.Done()
			defer func() { <-vagas }()
			t()
		})
	}
	wg.Wait()
}

// ConferirVersoes consulta os registros e grava o resultado, uma vez por dia. Desligada (padrão), não faz chamada alguma.
func (s *Service) ConferirVersoes(pai context.Context) error {
	if !s.cfg.Versoes {
		return nil
	}
	lista, comInventario, err := s.componentes(pai)
	if err != nil {
		return err
	}
	if sim, err := s.reservarConferencia(pai, resumoDosComponentes(lista)); err != nil || !sim {
		return err
	}
	ctx, cancelar := context.WithTimeout(pai, prazoConferencia)
	defer cancelar()
	var antes []linhaVersao
	var estados map[string]estadoFonte
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		if antes, err = linhasDeVersao(ctx, tx); err != nil {
			return err
		}
		estados, err = lerEstadoDasFontes(ctx, tx)
		return err
	}); err != nil {
		return err
	}
	cfg := fontesPublicas
	if s.atualizacoes.fontes != nil {
		cfg = *s.atualizacoes.fontes
	}
	fontes := map[string]*fonteRemota{}
	for _, n := range nomesDasFontes[1:] {
		fontes[n.chave] = &fonteRemota{agora: s.Now, espera: estados[n.chave].EsperarAte}
	}

	// versões novas
	type achada struct {
		versao string
		ok     bool
	}
	ultimas := make([]achada, len(lista))
	var tarefas []func()
	var pacotes []pacoteVersao
	for i, c := range lista {
		if ecossistemaOSV[c.eco] != "" {
			pacotes = append(pacotes, pacoteVersao{c.eco, c.nome, c.versao})
		}
		tarefas = append(tarefas, func() {
			var v string
			var err error
			switch {
			case c.eco == "postgres":
				v, err = ultimaDoPostgres(ctx, fontes["postgres"], cfg.Postgres, c.versao)
			case c.eco == "npm":
				v, err = ultimaDoNPM(ctx, fontes["npm"], cfg.NPM, c.nome)
			case c.nome == "stdlib":
				v, err = ultimaDoGo(ctx, fontes["golang"], cfg.Go, c.versao)
			default:
				v, err = ultimaDoModulo(ctx, fontes["modulos_go"], cfg.ModulosGo, c.nome)
			}
			ultimas[i] = achada{v, err == nil}
		})
	}
	// falhas conhecidas: uma consulta em lote e, depois, o detalhe de cada identificador
	var ids map[pacoteVersao][]string
	var idsOK bool
	tarefas = append([]func(){func() {
		var err error
		ids, err = falhasDosPacotes(ctx, fontes["osv"], cfg.OSV, pacotes)
		idsOK = err == nil
	}}, tarefas...)
	emParalelo(ctx, tarefas)

	var unicos []string
	for _, l := range ids {
		unicos = append(unicos, l...)
	}
	slices.Sort(unicos)
	unicos = slices.Compact(unicos)
	detalhes := map[string]detalheDeFalha{}
	var mu sync.Mutex
	tarefas = tarefas[:0]
	for _, id := range unicos[:min(len(unicos), maxDetalhesDeFalha)] {
		tarefas = append(tarefas, func() {
			var d detalheDeFalha
			if err := fontes["osv"].pedir(ctx, strings.TrimRight(cfg.OSV, "/")+"/v1/vulns/"+escaparCaminho(id), nil, &d); err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			detalhes[id] = d
		})
	}
	emParalelo(ctx, tarefas)
	// processo encerrando: nada é gravado como falha de fonte, e a conferência fica incompleta para ser tentada de novo
	if err := pai.Err(); err != nil {
		return err
	}

	agora := s.Now().UTC().Truncate(time.Microsecond) // a precisão do banco, para comparar com o que for lido
	porChave := map[[2]string]linhaVersao{}
	for _, l := range antes {
		porChave[[2]string{l.eco, l.nome}] = l
	}
	linhas := make([]linhaVersao, 0, len(lista))
	for i, c := range lista {
		l, existia := porChave[[2]string{c.eco, c.nome}]
		if !existia {
			l = linhaVersao{eco: c.eco, nome: c.nome}
		}
		if l.atual != c.versao {
			// a versão em uso mudou: o que se sabia das falhas era da anterior
			l.falhas, l.gravidade, l.falhasEm = nil, "", nil
		}
		l.area, l.atual = c.area, c.versao
		if u := ultimas[i]; u.ok {
			l.nova, l.conferidoEm = u.versao, &agora
		}
		if !maisNova(l.nova, l.atual) {
			l.nova = ""
		}
		switch {
		case ecossistemaOSV[c.eco] == "":
			l.falhasEm = l.conferidoEm
		case idsOK:
			f := agruparFalhas(ids[pacoteVersao{c.eco, c.nome, c.versao}], detalhes)
			// sem o detalhe nesta rodada, a gravidade já conhecida das mesmas falhas continua valendo
			if f.gravidade == "" && slices.Equal(f.ids, l.falhas) {
				f.gravidade = l.gravidade
			}
			l.falhas, l.gravidade, l.falhasEm = f.ids, f.gravidade, &agora
		}
		l.risco, l.motivo = "", ""
		if l.nova != "" {
			l.risco, l.motivo = riscoDaTroca(l.eco, l.atual, l.nova)
		}
		if len(l.falhas) > 0 {
			l.motivo = "seguranca"
		}
		linhas = append(linhas, l)
	}

	completa := true
	novos := map[string]estadoFonte{"inventario": {Disponivel: comInventario, AtualizadoEm: estados["inventario"].AtualizadoEm}}
	if comInventario {
		novos["inventario"] = estadoFonte{Disponivel: true, AtualizadoEm: &agora}
	}
	for chave, f := range fontes {
		e := estados[chave]
		if !f.usada {
			continue
		}
		e.Disponivel, e.EsperarAte = !f.falhou, f.espera
		if e.Disponivel {
			e.AtualizadoEm = &agora
		} else {
			completa = false
			slog.WarnContext(ctx, "console: fonte de versões sem resposta", "fonte", chave)
		}
		novos[chave] = e
	}
	return s.gravarVersoes(context.WithoutCancel(ctx), lista, linhas, comInventario, novos, agora, completa)
}

func (s *Service) gravarVersoes(ctx context.Context, lista []componenteEmUso, linhas []linhaVersao, comInventario bool, estados map[string]estadoFonte, agora time.Time, completa bool) error {
	estado, err := json.Marshal(estados)
	if err != nil {
		return err
	}
	ecos, nomes := make([]string, len(lista)), make([]string, len(lista))
	for i, c := range lista {
		ecos[i], nomes[i] = c.eco, c.nome
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		for _, l := range linhas {
			falhas := l.falhas
			if falhas == nil {
				falhas = []string{}
			}
			// issue e issue_versao são do pedido do dono: a conferência não os toca
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_atualizacoes (ecossistema, nome, area, atual, nova, motivo, gravidade, risco, falhas, conferido_em, falhas_em)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
				ON CONFLICT (ecossistema, nome) DO UPDATE SET area = $3, atual = $4, nova = $5, motivo = $6, gravidade = $7, risco = $8, falhas = $9, conferido_em = $10, falhas_em = $11`,
				l.eco, l.nome, l.area, l.atual, l.nova, l.motivo, l.gravidade, l.risco, falhas, l.conferidoEm, l.falhasEm); err != nil {
				return err
			}
		}
		// componente que saiu do sistema sai da lista; sem inventário não dá para saber, e nada é apagado
		if comInventario {
			if _, err := tx.Exec(ctx, `DELETE FROM plataforma_atualizacoes WHERE (ecossistema, nome) NOT IN (SELECT * FROM unnest($1::text[], $2::text[]))`, ecos, nomes); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2)
			ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, chaveVersoesFontes, string(estado)); err != nil {
			return err
		}
		r, err := lerRodada(ctx, tx, sqlTravarRodada)
		if err != nil {
			return err
		}
		r.Gravada, r.Completa, r.EmCurso = agora, completa, false
		return gravarRodada(ctx, tx, r)
	})
}
