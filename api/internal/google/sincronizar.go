package google

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
)

const (
	diasAtras    = 7  // a mesma janela do iCal (AGE-01): os últimos 7 dias…
	diasAFrente  = 86 // …e os próximos; juntos cabem nos 93 dias que a Agenda aceita numa consulta
	diasOcupado  = 60 // quanto do Google Agenda a pessoa traz como «Ocupado»
	maxOperacoes = 120
	maxOcupados  = 2000
)

// sessaoGoogle guarda o acesso da conexão durante uma sincronização e o renova uma vez se o provedor (Google ou Outlook) o recusar no meio do caminho.
type sessaoGoogle struct {
	s       *Service
	conexao uuid.UUID
	acesso  string
	renovou bool
}

func (s *Service) nova(conexao uuid.UUID) *sessaoGoogle { return &sessaoGoogle{s: s, conexao: conexao} }

func (g *sessaoGoogle) chamar(ctx context.Context, fn func(acesso string) error) error {
	if g.acesso == "" {
		c, err := g.s.integ.Token(ctx, g.conexao)
		if err != nil {
			return err
		}
		if g.acesso = c.Credenciais["access_token"]; g.acesso == "" {
			return errors.New("sem acesso guardado; conecte a conta de novo")
		}
	}
	err := fn(g.acesso)
	var e *ErroAPI
	if errors.As(err, &e) && e.NaoAutorizado() && !g.renovou {
		g.renovou = true
		c, err2 := g.s.integ.TokenRenovado(ctx, g.conexao)
		if err2 != nil {
			return err2
		}
		g.acesso = c.Credenciais["access_token"]
		return fn(g.acesso)
	}
	return err
}

// Resultado de uma sincronização.
type resultado struct{ criados, atualizados, apagados, ocupados, pendentes int }

// ---------- rotina de fundo ----------

// Iniciar liga a sincronização (motor comum platform/jobs): a cada minuto procura as pessoas cuja hora chegou. Várias réplicas podem
// rodar: cada pessoa é reservada por uma concessão curta na própria linha, então só uma instância trabalha nela.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "google agenda", AtrasoInicial: time.Minute, Intervalo: time.Minute, ErroJaRegistrado: true},
		func(c context.Context) error { return s.Rodar(c, s.agora()) })
}

// Rodar sincroniza quem está na hora. O papel nitrous_sys só enxerga os ids das empresas (função SECURITY DEFINER); o resto roda sob RLS.
func (s *Service) Rodar(ctx context.Context, agora time.Time) error {
	return jobs.PorEmpresa(ctx, s.db.Sys, `SELECT o_tenant FROM app_google_empresas() WHERE $1::timestamptz IS NOT NULL`, agora, "google agenda", "Google Agenda",
		func(c context.Context) error { return s.RodarEmpresa(c, agora) })
}

// RodarEmpresa sincroniza, uma pessoa por vez, as que estão na hora na empresa do contexto.
func (s *Service) RodarEmpresa(ctx context.Context, agora time.Time) error {
	var primeiro error
	for i := 0; i < maxPorRodada; i++ {
		v, err := s.reservar(ctx, agora)
		if err != nil {
			return err
		}
		if v == nil {
			break
		}
		if _, err := s.executar(ctx, *v); err != nil && primeiro == nil {
			primeiro = err
		}
	}
	return primeiro
}

func (s *Service) reservar(ctx context.Context, agora time.Time) (*vinculo, error) {
	var v vinculo
	var achou bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		v, achou, e = lerVinculoOpc(tx.QueryRow(ctx, `UPDATE google_vinculos SET lease_ate = $1 WHERE id = (
				SELECT id FROM google_vinculos WHERE estado = 'ativo' AND proxima_em <= $2 AND (lease_ate IS NULL OR lease_ate <= $2)
				ORDER BY proxima_em, id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING `+colunasVinculo, agora.Add(leaseSync), agora))
		return e
	})
	if err != nil || !achou {
		return nil, err
	}
	return &v, nil
}

// Sincronizar é o «Sincronizar agora» da pessoa logada: roda na hora, sem esperar a rotina. Respeita a concessão (não roda junto com ela).
func (s *Service) Sincronizar(ctx context.Context) (GoogleSincronizacao, error) {
	_, eu, err := pessoaLogada(ctx)
	if err != nil {
		return GoogleSincronizacao{}, err
	}
	agora := s.agora()
	var v vinculo
	var estado, prov string
	var reservado bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		v, reservado, e = lerVinculoOpc(tx.QueryRow(ctx, `UPDATE google_vinculos SET lease_ate = $2 WHERE user_id = $1 AND estado = 'ativo' AND (lease_ate IS NULL OR lease_ate <= $3)
			RETURNING `+colunasVinculo, eu, agora.Add(leaseSync), agora))
		if e != nil || reservado {
			return e
		}
		return tx.QueryRow(ctx, `SELECT coalesce((SELECT estado FROM google_vinculos WHERE user_id = $1), ''), coalesce((SELECT provedor FROM google_vinculos WHERE user_id = $1), 'google')`, eu).Scan(&estado, &prov)
	})
	if err == nil && !reservado {
		switch estado {
		case "":
			return GoogleSincronizacao{}, apperr.Conflict("Conecte a sua conta Google ou Outlook primeiro.")
		case "reconectar":
			return GoogleSincronizacao{}, apperr.Conflict("A autorização do " + nomeProvedor(prov) + " venceu ou foi revogada. Conecte a conta de novo.")
		}
		return GoogleSincronizacao{}, apperr.Conflict("A sincronização já está rodando. Tente de novo em instantes.")
	}
	if err != nil {
		return GoogleSincronizacao{}, err
	}
	r, err := s.executar(ctx, v)
	if err != nil {
		return GoogleSincronizacao{}, apperr.Conflict(mensagemDoProvedor(err, v.Provedor))
	}
	out := GoogleSincronizacao{Criados: r.criados, Atualizados: r.atualizados, Apagados: r.apagados, Ocupados: r.ocupados, Pendentes: r.pendentes}
	err = s.db.Tx(ctx, func(tx pgx.Tx) (e error) { out.Status, e = s.statusTx(ctx, tx, eu); return })
	return out, err
}

// mensagemDe é o texto do erro para a tela e para a coluna ultimo_erro: em português, sem dado de pessoa nem token.
func mensagemDe(err error) string { return mensagemDoProvedor(err, ProvGoogle) }

// mensagemDoProvedor é a mensagemDe com o nome do provedor da pessoa (Google ou Outlook).
func mensagemDoProvedor(err error, prov string) string {
	if errors.Is(err, integracoes.ErrReconectar) {
		return "A autorização do " + nomeProvedor(prov) + " venceu ou foi revogada. Conecte a conta de novo."
	}
	m := observ.Mascarar(err.Error())
	if r := []rune(m); len(r) > 290 {
		m = string(r[:290])
	}
	return m
}

func temporario(err error) bool {
	var e *ErroAPI
	return errors.As(err, &e) && e.Temporario()
}

// executar sincroniza uma pessoa já reservada e grava o resultado (a gravação sobrevive ao fim do prazo da sincronização).
func (s *Service) executar(ctx context.Context, v vinculo) (resultado, error) {
	c, cancela := context.WithTimeout(ctx, tempoSync)
	defer cancela()
	r, err := s.rodar(c, v)
	fim, cancelaFim := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancelaFim()
	agora := s.agora()
	estado, msg, prox := "ativo", "", agora.Add(intervaloSync)
	if err != nil {
		msg = mensagemDoProvedor(err, v.Provedor)
		if errors.Is(err, integracoes.ErrReconectar) {
			estado = "reconectar"
		} else if temporario(err) {
			prox = agora.Add(esperaFalha)
		}
		slog.Warn("google: sincronização falhou", "vinculo", v.ID, "provedor", v.Provedor, "err", msg)
		if estado == "ativo" && !temporario(err) {
			s.integ.MarcarErroEm(fim, v.ConexaoID, "erro", msg, agora)
		}
	} else {
		s.integ.MarcarSyncEm(fim, v.ConexaoID, agora)
	}
	if e := s.db.Tx(fim, func(tx pgx.Tx) error {
		_, e := tx.Exec(fim, `UPDATE google_vinculos SET estado = $2, ultimo_erro = $3, ultima_sync_em = CASE WHEN $3 = '' THEN $4 ELSE ultima_sync_em END,
			proxima_em = $5, lease_ate = NULL, updated_at = now() WHERE id = $1`, v.ID, estado, msg, agora, prox)
		return e
	}); e != nil && err == nil {
		err = e
	}
	return r, err
}

// ---------- uma sincronização ----------

type donoSync struct {
	nome  string
	perms []string
	ativo bool
}

func (s *Service) rodar(ctx context.Context, v vinculo) (resultado, error) {
	var d donoSync
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT u.nome, u.ativo, g.permissoes FROM users u JOIN grupos_acesso g ON g.id = u.grupo_id WHERE u.id = $1`, v.Pessoa).Scan(&d.nome, &d.ativo, &d.perms)
	}); err != nil {
		return resultado{}, err
	}
	if !d.ativo {
		return resultado{}, errors.New("o usuário foi desativado")
	}
	p := authctx.Atual(ctx)
	p.UserID, p.LojasDe, p.Perms, p.Nome, p.Tipo = v.Pessoa, v.Pessoa, d.perms, d.nome, "sistema"
	p.TodasLojas = authctx.Principal{Perms: d.perms}.Can("*")
	ctx = authctx.With(ctx, p) // as mesmas permissões, camadas e lojas da tela da pessoa
	cal := s.calendarioDe(v.Provedor)
	if cal == nil {
		return resultado{}, errors.New("o " + nomeProvedor(v.Provedor) + " não está configurado neste servidor")
	}
	g := s.nova(v.ConexaoID)
	var r resultado
	if v.EnviarAgenda && perms.Has(ctx, agenda.PermVer) {
		if err := s.enviarAgenda(ctx, g, cal, &v, &r); err != nil {
			return r, err
		}
	}
	if v.TrazerOcupado {
		if err := s.trazerOcupado(ctx, g, cal, v, &r); err != nil {
			return r, err
		}
	}
	return r, nil
}

// epoca é a «ocorrência» dos itens sem repetição: uma chave fixa, para o horário poder mudar sem criar outro evento no Google.
var epoca = time.Unix(0, 0).UTC()

type chaveEvento struct {
	item uuid.UUID
	oc   time.Time
}

type desejado struct {
	chave       chaveEvento
	ev          Evento
	inicio, fim time.Time
	hash        string
}

type existente struct {
	id           uuid.UUID
	evento, hash string
	inicio       time.Time
}

func idEvento() string { return strings.ReplaceAll(uuid.NewString(), "-", "") }

// paraEventos transforma os itens próprios da pessoa em eventos. Item concluído continua no Google, marcado com «✓».
func paraEventos(itens []agenda.AgendaItem, appURL string) map[chaveEvento]desejado {
	out := map[chaveEvento]desejado{}
	for _, it := range itens {
		if it.Camada != agenda.CamadaMeus || it.Ocupado {
			continue
		}
		id, err := uuid.Parse(it.ID)
		if err != nil {
			continue
		}
		oc := epoca
		if it.Ocorrencia != "" {
			if d, err := time.Parse(time.DateOnly, it.Ocorrencia); err == nil {
				oc = d.UTC()
			}
		}
		ini, fim := it.Inicio.UTC(), it.Inicio.UTC()
		if it.Fim != nil && it.Fim.After(ini) {
			fim = it.Fim.UTC()
		}
		titulo := it.Titulo
		if it.Concluido {
			titulo = "✓ " + titulo
		}
		desc := strings.TrimSpace(it.Descricao)
		if desc != "" {
			desc += "\n\n"
		}
		desc += "Do Nitrous (" + it.Tipo + "). Para mudar, edite na Agenda do Nitrous: " + strings.TrimRight(appURL, "/") + "/agenda"
		ev := Evento{Titulo: titulo, Descricao: desc, Local: it.Local, Inicio: ini, Fim: fim, DiaTodo: it.DiaTodo, Dia: it.Dia}
		soma := token.HashHex(fmt.Sprintf("%s|%s|%s|%d|%d|%t|%s", ev.Titulo, ev.Descricao, ev.Local, ini.Unix(), fim.Unix(), ev.DiaTodo, ev.Dia))
		k := chaveEvento{id, oc}
		out[k] = desejado{chave: k, ev: ev, inicio: ini, fim: fim, hash: soma}
	}
	return out
}

func (s *Service) garantirCalendario(ctx context.Context, g *sessaoGoogle, cal Calendario, v *vinculo) error {
	if v.CalendarioID != "" {
		var existe bool
		if err := g.chamar(ctx, func(a string) (e error) { existe, e = cal.ExisteCalendario(ctx, a, v.CalendarioID); return }); err != nil {
			return err
		}
		if existe {
			return nil
		}
		// a pessoa apagou o calendário no provedor: recomeça (cria outro e reenvia tudo)
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `DELETE FROM google_agenda_eventos WHERE vinculo_id = $1 AND sentido = 'saida'`, v.ID)
			return e
		}); err != nil {
			return err
		}
	}
	var id string
	if err := g.chamar(ctx, func(a string) (e error) { id, e = cal.CriarCalendario(ctx, a, nomeCalendario); return }); err != nil {
		return err
	}
	v.CalendarioID = id
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE google_vinculos SET calendario_id = $2, updated_at = now() WHERE id = $1`, v.ID, id)
		return e
	})
}

func (s *Service) enviarAgenda(ctx context.Context, g *sessaoGoogle, cal Calendario, v *vinculo, r *resultado) error {
	if err := s.garantirCalendario(ctx, g, cal, v); err != nil {
		return err
	}
	hoje := s.agora().In(br.Fuso)
	de, ate := hoje.AddDate(0, 0, -diasAtras).Format(time.DateOnly), hoje.AddDate(0, 0, diasAFrente).Format(time.DateOnly)
	vis, err := s.agenda.Visao(ctx, agenda.AgendaFiltro{De: de, Ate: ate, Escopo: agenda.EscopoMinhas, Camadas: []string{agenda.CamadaMeus}})
	if err != nil {
		return err
	}
	quer := paraEventos(vis.Itens, s.appURL)
	temos := map[chaveEvento]existente{}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, item_id, ocorrencia, google_evento_id, hash, inicio FROM google_agenda_eventos WHERE vinculo_id = $1 AND sentido = 'saida'`, v.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k chaveEvento
			var x existente
			if err := rows.Scan(&x.id, &k.item, &k.oc, &x.evento, &x.hash, &x.inicio); err != nil {
				return err
			}
			k.oc = k.oc.UTC() // o banco devolve no fuso local; a chave só casa com a de paraEventos (UTC) se vier no mesmo fuso
			temos[k] = x
		}
		return rows.Err()
	}); err != nil {
		return err
	}
	iniJanela, _ := time.ParseInLocation(time.DateOnly, de, br.Fuso)
	fimJanela, _ := time.ParseInLocation(time.DateOnly, ate, br.Fuso)
	fimJanela = fimJanela.AddDate(0, 0, 1)

	// 1) o que sumiu da agenda (apagado, movido para fora da janela ou concluído e removido) sai do Google
	var apagar []existente
	for k, x := range temos {
		if _, ok := quer[k]; !ok && !x.inicio.Before(iniJanela) && x.inicio.Before(fimJanela) {
			apagar = append(apagar, x)
		}
	}
	var mudar, criar []desejado
	for k, d := range quer {
		x, ok := temos[k]
		switch {
		case !ok:
			criar = append(criar, d)
		case x.hash != d.hash:
			mudar = append(mudar, d)
		}
	}
	// ordem estável: a primeira rodada leva as mudanças mais próximas de hoje
	slices.SortFunc(criar, func(a, b desejado) int { return a.inicio.Compare(b.inicio) })
	slices.SortFunc(mudar, func(a, b desejado) int { return a.inicio.Compare(b.inicio) })
	feitas := 0
	cabe := func() bool {
		if feitas >= maxOperacoes {
			r.pendentes++
			return false
		}
		feitas++
		return true
	}
	for _, x := range apagar {
		if !cabe() {
			continue
		}
		if x.evento != "" {
			if err := g.chamar(ctx, func(a string) error { return cal.ApagarEvento(ctx, a, v.CalendarioID, x.evento) }); err != nil {
				return err
			}
		}
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `DELETE FROM google_agenda_eventos WHERE id = $1`, x.id)
			return e
		}); err != nil {
			return err
		}
		r.apagados++
	}
	for _, d := range mudar {
		if !cabe() {
			continue
		}
		x := temos[d.chave]
		if err := s.enviar(ctx, g, cal, v.CalendarioID, x.id, x.evento, x.hash == "", d); err != nil {
			return err
		}
		if x.hash == "" {
			r.criados++ // a linha já existia, mas o evento nunca chegou ao Google (falha ou queda na rodada anterior)
		} else {
			r.atualizados++
		}
	}
	for _, d := range criar {
		if !cabe() {
			continue
		}
		// a linha nasce antes da chamada (com o id do evento escolhido por nós): se a chamada chegar ao Google e o Nitrous cair, a próxima
		// rodada reenvia com o MESMO id e o Google responde «já existe», sem duplicar
		linha, evento := uuid.Must(uuid.NewV7()), idEvento()
		if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, `INSERT INTO google_agenda_eventos (id, vinculo_id, sentido, item_id, ocorrencia, google_evento_id, inicio, fim) VALUES ($1, $2, 'saida', $3, $4, $5, $6, $7)`,
				linha, v.ID, d.chave.item, d.chave.oc, evento, d.inicio, d.fim)
			return e
		}); err != nil {
			return err
		}
		if err := s.enviar(ctx, g, cal, v.CalendarioID, linha, evento, true, d); err != nil {
			return err
		}
		r.criados++
	}
	// linhas velhas demais (fora da janela há mais de 30 dias) saem do mapa; o evento antigo fica no Google como histórico
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `DELETE FROM google_agenda_eventos WHERE vinculo_id = $1 AND sentido = 'saida' AND inicio < $2`, v.ID, iniJanela.AddDate(0, 0, -30))
		return e
	})
}

// enviar grava o evento no provedor (cria quando é novo, troca o conteúdo quando já existe) e guarda o que foi enviado. O id que o provedor
// devolve é o que vale daí em diante: no Google é a chave escolhida pelo Nitrous; no Outlook, o id do servidor (a chave vai como transactionId).
func (s *Service) enviar(ctx context.Context, g *sessaoGoogle, cal Calendario, calendario string, linha uuid.UUID, evento string, novo bool, d desejado) error {
	d.ev.ID = evento
	var err error
	if !novo {
		err = g.chamar(ctx, func(a string) error { return cal.AtualizarEvento(ctx, a, calendario, evento, d.ev) })
		var e *ErroAPI
		if errors.As(err, &e) && e.Sumiu() { // a pessoa apagou o evento no provedor: cria outro
			novo, evento, err = true, idEvento(), nil
			d.ev.ID = evento
		}
	}
	if novo && err == nil {
		err = g.chamar(ctx, func(a string) error {
			id, e := cal.InserirEvento(ctx, a, calendario, d.ev)
			var ea *ErroAPI
			if errors.As(e, &ea) && ea.JaExiste() {
				id, e = d.ev.ID, cal.AtualizarEvento(ctx, a, calendario, d.ev.ID, d.ev)
			}
			if e == nil && id != "" {
				evento = id
			}
			return e
		})
	}
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, `UPDATE google_agenda_eventos SET hash = $2, inicio = $3, fim = $4, google_evento_id = $5, updated_at = now() WHERE id = $1`, linha, d.hash, d.inicio, d.fim, evento)
		return e
	})
}

// trazerOcupado troca os blocos «Ocupado» da pessoa pelos que o Google informa agora. O Google só devolve os intervalos.
func (s *Service) trazerOcupado(ctx context.Context, g *sessaoGoogle, cal Calendario, v vinculo, r *resultado) error {
	hoje := s.agora().In(br.Fuso)
	de, _ := time.ParseInLocation(time.DateOnly, hoje.AddDate(0, 0, -1).Format(time.DateOnly), br.Fuso)
	ate := de.AddDate(0, 0, diasOcupado+1)
	var faixas []Faixa
	if err := g.chamar(ctx, func(a string) (e error) { faixas, e = cal.Ocupado(ctx, a, de, ate); return }); err != nil {
		return err
	}
	faixas = juntar(faixas)
	if len(faixas) > maxOcupados {
		faixas = faixas[:maxOcupados]
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM google_agenda_eventos WHERE vinculo_id = $1 AND sentido = 'ocupado'`, v.ID); err != nil {
			return err
		}
		for _, f := range faixas {
			if _, err := tx.Exec(ctx, `INSERT INTO google_agenda_eventos (vinculo_id, sentido, inicio, fim) VALUES ($1, 'ocupado', $2, $3)`, v.ID, f.Inicio, f.Fim); err != nil {
				return err
			}
		}
		return nil
	})
	r.ocupados = len(faixas)
	return err
}

// juntar ordena os intervalos e une os que se tocam ou se sobrepõem.
func juntar(fs []Faixa) []Faixa {
	slices.SortFunc(fs, func(a, b Faixa) int { return a.Inicio.Compare(b.Inicio) })
	var out []Faixa
	for _, f := range fs {
		if n := len(out); n > 0 && !f.Inicio.After(out[n-1].Fim) {
			if f.Fim.After(out[n-1].Fim) {
				out[n-1].Fim = f.Fim
			}
			continue
		}
		out = append(out, f)
	}
	return out
}
