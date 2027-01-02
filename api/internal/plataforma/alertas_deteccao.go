package plataforma

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/whatsapp"
	"nitrous/api/internal/registros"
)

// condicao é algo que está acontecendo agora. A chave identifica o episódio enquanto ele durar.
type condicao struct {
	chave, item, nivel, titulo, detalhe, area, codigo string
	empresa                                           *uuid.UUID
	// segue: mantém aberto o episódio que já existe, sem abrir um novo
	segue bool
}

func (c condicao) espelho() bool { return strings.HasPrefix(c.chave, prefixoEspelhos) }

func mensagemDeAlerta(para, corpo string) whatsapp.Mensagem {
	return whatsapp.Mensagem{Para: para, Texto: corpo, Referencia: "alerta-console"}
}

// detectarAlertas confere os padrões, abre e encerra os episódios e envia o que falta pelos canais ligados. Não depende de e-mail.
func (s *Service) detectarAlertas(ctx context.Context) error {
	if len(s.donos) == 0 {
		return nil
	}
	agora := s.Now()
	s.mu.Lock()
	if s.detectando || (!s.detectadoEm.IsZero() && agora.Sub(s.detectadoEm) < passoAlertas) {
		s.mu.Unlock()
		return nil
	}
	s.detectando, s.detectadoEm = true, agora
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.detectando = false; s.mu.Unlock() }()

	var cfg canaisGravados
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { cfg, e = lerCanais(ctx, tx, false); return }); err != nil {
		return err
	}
	var atuais []condicao
	// encerraveis: só o que foi lido por inteiro nesta rodada encerra episódio; falha de leitura não é solução
	encerraveis := map[string]bool{}

	padroes, err := s.padroes(ctx, agora)
	if err == nil {
		atuais = append(atuais, padroes...)
		for _, i := range []string{itemRepetidos, itemExclusao, itemAcesso, itemIntegracao} {
			encerraveis[i] = true
		}
	} else {
		slog.ErrorContext(ctx, "console: padrões dos alertas", "err", err)
	}
	if f, err := s.filas(ctx); err == nil {
		encerraveis[itemTarefa] = true
		for _, t := range f.Tarefas {
			if t.atraso != "" {
				atuais = append(atuais, condicao{chave: itemTarefa + "|" + t.Nome, item: itemTarefa, nivel: "atencao", titulo: "Tarefa não executada: " + t.Nome,
					detalhe: t.atraso})
			}
		}
		for _, nome := range f.naCarencia {
			atuais = append(atuais, condicao{chave: itemTarefa + "|" + nome, item: itemTarefa, segue: true})
		}
	} else {
		slog.ErrorContext(ctx, "console: tarefas dos alertas", "err", err)
	}
	if b, err := s.banco(ctx); err == nil {
		encerraveis[itemBackup] = true
		for _, a := range b.Alertas {
			if a.Titulo == tituloSemBackup || a.Titulo == tituloBackupAtrasado || a.Titulo == tituloCopiaAtrasada {
				atuais = append(atuais, condicao{chave: prefixoEspelhos + chaveAlerta(a), item: itemBackup, nivel: a.Nivel, titulo: a.Titulo, detalhe: a.Detalhe})
			}
		}
	} else {
		slog.ErrorContext(ctx, "console: backup dos alertas", "err", err)
	}
	if e, err := s.erros(ctx); err == nil {
		encerraveis[itemErroNovo] = e.Sentry.completo
		for _, a := range e.Sentry.porProblema {
			// o título do Sentry vem de texto de erro: não vai para a notificação
			atuais = append(atuais, condicao{chave: prefixoEspelhos + chaveAlerta(a), item: itemErroNovo, nivel: a.Nivel, titulo: "Erro novo em produção",
				detalhe: "Problema " + a.codigo + " no Sentry.", codigo: a.codigo})
		}
	} else {
		slog.ErrorContext(ctx, "console: erros dos alertas", "err", err)
	}
	if s.mensalidades.Ligada() {
		if c, err := s.alertasDeCobranca(ctx, agora); err == nil {
			encerraveis[itemCobranca] = true
			atuais = append(atuais, c...)
		} else {
			slog.ErrorContext(ctx, "console: cobrança dos alertas", "err", err)
		}
	}
	ideia, err := s.ideiasDaSemana(ctx, agora)
	if err == nil {
		encerraveis[itemIdeia] = true
		atuais = append(atuais, ideia...)
	} else {
		slog.ErrorContext(ctx, "console: ideias dos alertas", "err", err)
	}

	if err := s.gravarEpisodios(ctx, cfg, atuais, encerraveis, agora); err != nil {
		return err
	}
	return s.entregarAlertas(ctx, cfg, agora)
}

// padroes lê as contagens de app_console_alertas_padroes e monta as condições.
func (s *Service) padroes(ctx context.Context, agora time.Time) ([]condicao, error) {
	limites, err := json.Marshal(map[string]int{"erro_qtd": erroRepetidoQtd, "erro_min": erroRepetidoMin, "pico_qtd": erroPicoQtd, "pico_vezes": erroPicoVezes,
		"exclusao_qtd": exclusaoQtd, "exclusao_min": exclusaoMin, "acesso_qtd": acessoQtd, "acesso_min": acessoMin, "integracao_horas": integracaoHoras})
	if err != nil {
		return nil, err
	}
	areas, err := json.Marshal(registros.AreasDasEntidades())
	if err != nil {
		return nil, err
	}
	type linha struct {
		tipo, area, codigo string
		empresa            *uuid.UUID
		total              int64
		base               float64
	}
	var linhas []linha
	nomes := map[uuid.UUID]string{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tipo, empresa, area, codigo, total, base::float8 FROM app_console_alertas_padroes($1, $2, $3) ORDER BY tipo, empresa, area, codigo`, agora, string(limites), string(areas))
		if err != nil {
			return err
		}
		defer rows.Close()
		var ids []uuid.UUID
		for rows.Next() {
			var l linha
			if err := rows.Scan(&l.tipo, &l.empresa, &l.area, &l.codigo, &l.total, &l.base); err != nil {
				return err
			}
			linhas = append(linhas, l)
			if l.empresa != nil {
				ids = append(ids, *l.empresa)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		nr, err := tx.Query(ctx, `SELECT id, nome FROM app_console_tenants() WHERE id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		defer nr.Close()
		for nr.Next() {
			var id uuid.UUID
			var n string
			if err := nr.Scan(&id, &n); err != nil {
				return err
			}
			nomes[id] = n
		}
		return nr.Err()
	})
	if err != nil {
		return nil, err
	}
	// mesma área com várias ações repetidas é um alerta só (o link abre os registros da área)
	porChave := map[string]condicao{}
	var ordem []string
	add := func(c condicao) {
		if _, ok := porChave[c.chave]; !ok {
			porChave[c.chave] = c
			ordem = append(ordem, c.chave)
		}
	}
	for _, l := range linhas {
		var empresa, sufixo string
		if l.empresa != nil {
			empresa, sufixo = nomes[*l.empresa], l.empresa.String()
			if empresa == "" {
				empresa = "Empresa não identificada"
			}
		}
		n := int(l.total)
		switch l.tipo {
		case "erro_repetido":
			add(condicao{chave: itemRepetidos + "|" + l.area, item: itemRepetidos, nivel: "atencao", area: l.area, titulo: "Erros repetidos em " + registros.NomeArea(l.area),
				detalhe: fmt.Sprintf("%d erros da mesma ação nos últimos %d minutos.", n, erroRepetidoMin)})
		case "erro_pico":
			add(condicao{chave: itemRepetidos + "|pico", item: itemRepetidos, nivel: "atencao", titulo: "Erros em aumento",
				detalhe: fmt.Sprintf("%d erros na última hora; a média das 24 horas anteriores é de %s por hora.", n, br.Virgula(strconv.FormatFloat(l.base, 'f', 1, 64)))})
		case "exclusao":
			add(condicao{chave: itemExclusao + "|" + sufixo, item: itemExclusao, nivel: "critico", empresa: l.empresa, titulo: "Exclusão em grande quantidade",
				detalhe: fmt.Sprintf("%s: %d exclusões por uma mesma pessoa em %d minutos.", empresa, n, exclusaoMin)})
		case "acesso":
			add(condicao{chave: itemAcesso + "|" + sufixo, item: itemAcesso, nivel: "atencao", empresa: l.empresa, titulo: "Acesso fora do padrão",
				detalhe: fmt.Sprintf("%s: %d acessos recusados da mesma pessoa em %d minutos.", empresa, n, acessoMin)})
		case "integracao_segue":
			add(condicao{chave: itemIntegracao + "|" + sufixo + "|" + l.codigo, item: itemIntegracao, segue: true})
		case "integracao":
			add(condicao{chave: itemIntegracao + "|" + sufixo + "|" + l.codigo, item: itemIntegracao, nivel: "atencao", empresa: l.empresa,
				titulo: "Integração parada: " + registros.NomeProvedor(l.codigo), detalhe: fmt.Sprintf("%s: somente falhas há mais de %d horas.", empresa, integracaoHoras)})
		}
	}
	out := make([]condicao, 0, len(ordem))
	for _, k := range ordem {
		out = append(out, porChave[k])
	}
	return out, nil
}

// portaoDaSemana é a última segunda-feira às 9 h (Brasília) que já passou.
func portaoDaSemana(agora time.Time) time.Time {
	l := agora.In(br.Local())
	g := time.Date(l.Year(), l.Month(), l.Day()-(int(l.Weekday())+6)%7, ideiaHora, 0, 0, 0, br.Local())
	if g.After(l) {
		g = g.AddDate(0, 0, -7)
	}
	return g
}

func (s *Service) ideiasDaSemana(ctx context.Context, agora time.Time) ([]condicao, error) {
	g := portaoDaSemana(agora)
	var n int
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_ideias WHERE criado_em >= $1 AND criado_em < $2`, g.AddDate(0, 0, -7), g).Scan(&n)
	})
	if err != nil || n == 0 {
		return nil, err
	}
	return []condicao{{chave: itemIdeia + "|" + br.DataEm(g), item: itemIdeia, nivel: "info", titulo: "Nova ideia recebida",
		detalhe: texto.Plural(n, "ideia registrada", "ideias registradas") + " nos sete dias anteriores."}}, nil
}

// gravarEpisodios abre o que é novo (uma vez, e com aviso no sino) e encerra o que parou.
func (s *Service) gravarEpisodios(ctx context.Context, cfg canaisGravados, atuais []condicao, encerraveis map[string]bool, agora time.Time) error {
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		vivas := map[string]bool{}
		for _, c := range atuais {
			p := cfg.item(c.item)
			// espelho (backup e erro do Sentry) já tem aviso próprio: o item ligado ou não só muda os canais novos
			if !p.Ativo && !c.espelho() {
				continue
			}
			vivas[c.chave] = true
			if c.segue {
				continue
			}
			var entregue *time.Time
			if !p.Ativo || (!cfg.Push && !cfg.WhatsApp) {
				entregue = &agora // canal desligado não guarda fila: ligar depois não dispara o que é antigo
			}
			tag, err := tx.Exec(ctx, `INSERT INTO plataforma_deteccoes (chave, item, nivel, titulo, detalhe, area_registro, empresa_id, codigo, primeiro_em, entregue_em)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
				ON CONFLICT (chave) DO UPDATE SET nivel = EXCLUDED.nivel, titulo = EXCLUDED.titulo, detalhe = EXCLUDED.detalhe, primeiro_em = EXCLUDED.primeiro_em,
				entregue_em = EXCLUDED.entregue_em, resolvido_em = NULL WHERE plataforma_deteccoes.resolvido_em IS NOT NULL`,
				c.chave, c.item, c.nivel, c.titulo, c.detalhe, c.area, c.empresa, c.codigo, agora, entregue)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 || c.espelho() {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO plataforma_sino (id, criado_em, nivel, area, titulo, detalhe) VALUES ($1,$2,$3,'alertas',$4,$5)`,
				uuid.Must(uuid.NewV7()), agora, c.nivel, c.titulo, c.detalhe); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT chave, item FROM plataforma_deteccoes WHERE resolvido_em IS NULL AND primeiro_em < $1`, agora) // o que outra instância acabou de abrir não fecha aqui
		if err != nil {
			return err
		}
		fechar := map[string]bool{}
		for rows.Next() {
			var chave, item string
			if err := rows.Scan(&chave, &item); err != nil {
				rows.Close()
				return err
			}
			// item desligado encerra o que estava aberto; ligado, só encerra o que foi lido por inteiro
			if !vivas[chave] && (encerraveis[item] || (!cfg.item(item).Ativo && !strings.HasPrefix(chave, prefixoEspelhos))) {
				fechar[chave] = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, k := range slices.Sorted(maps.Keys(fechar)) { // ordem fixa, como no resumo.go (ROB-80)
			if _, err := tx.Exec(ctx, `UPDATE plataforma_deteccoes SET resolvido_em = $2 WHERE chave = $1`, k, agora); err != nil {
				return err
			}
		}
		return nil
	})
}

func noSilencio(agora time.Time) bool {
	h := agora.In(br.Local()).Hour()
	return h >= silencioDe || h < silencioAte
}

// entregarAlertas manda o que está pendente pelos canais ligados: um aviso por item, mesmo com vários casos. O horário de
// silêncio segura os que não são graves; quando ele termina, o que segue aberto sai normalmente e o que já acabou vai num resumo só,
// nunca como se fosse atual. A marca de entrega vem antes do envio: uma falha não vira repetição a cada minuto.
func (s *Service) entregarAlertas(ctx context.Context, cfg canaisGravados, agora time.Time) error {
	if !cfg.Push && !cfg.WhatsApp {
		return s.db.SysTx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE plataforma_deteccoes SET entregue_em = $1 WHERE entregue_em IS NULL`, agora)
			return err
		})
	}
	type pendente struct{ item, titulo, area string }
	var enviar []pendente
	var encerrados int
	var encerradoGrave bool
	silencio := cfg.Silencio && noSilencio(agora)
	var itens, desligados []string
	for _, i := range s.catalogo() {
		switch {
		case !cfg.item(i.codigo).Ativo:
			desligados = append(desligados, i.codigo)
		case !silencio || cfg.item(i.codigo).Grave:
			itens = append(itens, i.codigo)
		}
	}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// item desligado depois de detectado não fica na fila para sair quando for religado
		if _, err := tx.Exec(ctx, `UPDATE plataforma_deteccoes SET entregue_em = $1 WHERE entregue_em IS NULL AND item = ANY($2)`, agora, desligados); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE plataforma_deteccoes SET entregue_em = $1 WHERE entregue_em IS NULL AND item = ANY($2)
			RETURNING item, titulo, area_registro, resolvido_em IS NOT NULL`, agora, itens)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p pendente
			var encerrado bool
			if err := rows.Scan(&p.item, &p.titulo, &p.area, &encerrado); err != nil {
				return err
			}
			if encerrado {
				encerrados++
				encerradoGrave = encerradoGrave || cfg.item(p.item).Grave
				continue
			}
			enviar = append(enviar, p)
		}
		return rows.Err()
	})
	if err != nil {
		return err
	}
	var errs []error
	avisar := func(titulo, area string, grave bool) {
		if cfg.Push {
			if _, err := s.empurrar(ctx, nil, titulo, area); err != nil {
				errs = append(errs, err)
			}
		}
		if cfg.WhatsApp && grave {
			if _, err := s.mandarWhatsApp(ctx, "Nitrous · "+titulo+"\n"+area+"\nAbra o console para ver os detalhes."); err != nil {
				errs = append(errs, err)
			}
		}
	}
	for _, i := range s.catalogo() {
		var grupo []pendente
		for _, p := range enviar {
			if p.item == i.codigo {
				grupo = append(grupo, p)
			}
		}
		if len(grupo) == 0 {
			continue
		}
		titulo, area := grupo[0].titulo, areaDoAlerta(i.codigo, grupo[0].area)
		if len(grupo) > 1 {
			titulo = fmt.Sprintf("%s: %d alertas", i.nome, len(grupo))
			area = "Console do Nitrous"
		}
		avisar(titulo, area, cfg.item(i.codigo).Grave)
	}
	if encerrados > 0 {
		avisar("Alertas encerrados no horário de silêncio", texto.Plural(encerrados, "alerta ocorreu durante o horário de silêncio e já foi encerrado.",
			"alertas ocorreram durante o horário de silêncio e já foram encerrados."), encerradoGrave)
	}
	return errors.Join(errs...)
}

// areaDoAlerta é o assunto que acompanha o título na notificação; nunca o nome de uma empresa.
func areaDoAlerta(item, area string) string {
	switch {
	case area != "":
		return registros.NomeArea(area)
	case item == itemBackup:
		return "Banco e backup"
	case item == itemErroNovo, item == itemRepetidos:
		return "Erros e desempenho"
	case item == itemTarefa:
		return "Filas e tarefas"
	case item == itemIdeia:
		return "Ideias e novas funções"
	case item == itemCobranca:
		return "Cobrança das mensalidades"
	case item == itemIntegracao:
		return "Integrações"
	default:
		return "Segurança"
	}
}

// ---------- «Alertas recentes» ----------

type recenteBruto struct {
	AlertaRecente
	item, area, codigo string
	chave              string // a do alerta por e-mail, que diz a origem
	empresa            *uuid.UUID
}

// lerRecentes junta os alertas enviados por e-mail (plataforma_alertas) com as detecções. O espelho some quando o original está lá.
func lerRecentes(ctx context.Context, tx pgx.Tx) ([]recenteBruto, error) {
	var out []recenteBruto
	rows, err := tx.Query(ctx, `SELECT item, nivel, titulo, detalhe, primeiro_em, resolvido_em, area_registro, empresa_id, codigo FROM plataforma_deteccoes d
		WHERE NOT EXISTS (SELECT 1 FROM plataforma_alertas a WHERE d.chave = 'espelho:' || a.chave
			AND (a.resolvido_em IS NULL OR (d.resolvido_em IS NOT NULL AND a.resolvido_em >= d.primeiro_em))) ORDER BY primeiro_em DESC, chave LIMIT $1`, alertasRecentes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r recenteBruto
		if err := rows.Scan(&r.item, &r.Nivel, &r.Titulo, &r.Detalhe, &r.Quando, &r.ResolvidoEm, &r.area, &r.empresa, &r.codigo); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ar, err := tx.Query(ctx, `SELECT chave, nivel, area, titulo, primeiro_em, resolvido_em FROM plataforma_alertas ORDER BY primeiro_em DESC, chave LIMIT $1`, alertasRecentes)
	if err != nil {
		return nil, err
	}
	defer ar.Close()
	for ar.Next() {
		var r recenteBruto
		var chave, area string
		if err := ar.Scan(&chave, &r.Nivel, &area, &r.Titulo, &r.Quando, &r.ResolvidoEm); err != nil {
			return nil, err
		}
		if cod, ok := strings.CutPrefix(chave, "erros|sentry:"); ok {
			r.item, r.codigo = itemErroNovo, cod
		} else {
			r.item, r.chave = "email:"+area, chave
		}
		out = append(out, r)
	}
	if err := ar.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(out, func(a, b recenteBruto) int { return b.Quando.Compare(a.Quando) })
	if len(out) > alertasRecentes {
		out = out[:alertasRecentes]
	}
	return out, nil
}

// comDestinos põe em cada alerta o endereço da tela que mostra o caso e, no erro do Sentry, a issue do GitHub.
func (s *Service) comDestinos(ctx context.Context, brutos []recenteBruto) ([]AlertaRecente, error) {
	var codigos []string
	for _, r := range brutos {
		if r.codigo != "" {
			codigos = append(codigos, r.codigo)
		}
	}
	vinculos := map[string]int{}
	if len(codigos) > 0 {
		v, err := s.vinculosDosProblemas(ctx, codigos)
		if err != nil {
			return nil, err
		}
		vinculos = v
	}
	out := make([]AlertaRecente, 0, len(brutos))
	agora := s.Now()
	for _, r := range brutos {
		a := r.AlertaRecente
		a.Destino = destinoDoAlerta(r, agora)
		if n := vinculos[r.codigo]; r.codigo != "" && n > 0 {
			a.IssueURL = s.urlDaIssue(n)
		}
		out = append(out, a)
	}
	return out, nil
}

func destinoDoAlerta(r recenteBruto, agora time.Time) string {
	logs := func(extra url.Values) string {
		periodo := "30d"
		switch {
		case br.DataEm(r.Quando) == br.DataEm(agora):
			periodo = "hoje"
		case agora.Sub(r.Quando) < 7*24*time.Hour:
			periodo = "7d"
		}
		extra.Set("periodo", periodo)
		if r.empresa != nil {
			extra.Set("empresa", r.empresa.String())
		}
		return "#logs?" + extra.Encode()
	}
	switch r.item {
	case itemBackup, "email:banco":
		return "#banco"
	case itemErroNovo, "email:erros":
		return "#erros"
	case itemRepetidos:
		v := url.Values{"gravidade": {"erro"}}
		if r.area != "" {
			v.Set("area", r.area)
		}
		return logs(v)
	case itemExclusao:
		return logs(url.Values{"tipo": {"alteracoes"}})
	case itemAcesso:
		return logs(url.Values{"tipo": {"acessos"}, "gravidade": {"aviso"}})
	case itemIntegracao:
		return logs(url.Values{"tipo": {"integracoes"}})
	case itemTarefa:
		return "#filas"
	case "email:empresas":
		return telaDoAlertaDeEmpresas(r.chave)
	case itemIdeia:
		return "#ideias"
	case "email:vps":
		return "#vps"
	case "email:dominio":
		return "#dominio"
	case "email:fiscal":
		return "#fiscal"
	case "email:ia":
		return "#ia"
	}
	return ""
}

// «empresas» é a área geral dos alertas por e-mail: a tela sai do texto da chave. O teste alertas_destino_test.go passa por aqui a
// chave de cada origem; origem que não está na lista fica sem botão.
var telasDeEmpresas = []struct{ trecho, tela string }{
	{"empresas|O plano ", "#custos"}, // primeiro: o nome do plano é livre
	{"custos mensais", "#custos"},
	{"com erro na fila «", "#filas"},
	{"integração(ões) com problema", "#integracoes"},
	{"por senhas erradas", "#seguranca"},
	{"avisos de senha errada", "#seguranca"},
	{"códigos de duas etapas", "#seguranca"},
	{"segredos cifrados", "#seguranca"},
	{"chave anterior do cofre", "#seguranca"},
}

func telaDoAlertaDeEmpresas(chave string) string {
	for _, t := range telasDeEmpresas {
		if strings.Contains(chave, t.trecho) {
			return t.tela
		}
	}
	return ""
}
