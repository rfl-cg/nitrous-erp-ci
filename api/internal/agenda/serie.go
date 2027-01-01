package agenda

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
)

// AG-07: a série repetida. A tabela guarda UMA linha (agenda_itens.rrule) e as exceções (agenda_excecoes); a consulta expande as
// ocorrências do intervalo sem gravar linhas. Este arquivo liga a regra (recorrencia.go) ao banco, às exceções, à edição com escopo
// («só esta / esta e as próximas / todas») e aos lembretes (um aviso por vez, o da próxima ocorrência).

const (
	acaoCancelada = "cancelada"
	acaoAlterada  = "alterada"

	// folgaDias: a expansão olha este tanto antes e depois do intervalo, para achar a ocorrência movida para dentro dele.
	folgaDias = 45
	// janelaAbertos: tarefas e retornos repetidos em atraso aparecem até este tanto de dias para trás.
	janelaAbertos = 30
	// horizonteDias: até onde procurar a próxima ocorrência para o lembrete.
	horizonteDias = 400
)

// excecao é o que a pessoa mudou numa ocorrência da série (chave: o dia original, AAAA-MM-DD).
type excecao struct {
	Acao        string
	Inicio, Fim *time.Time
	Titulo      *string
	ConcluidoEm *time.Time
	Resultado   string
}

// ocorr é uma ocorrência já com as exceções aplicadas.
type ocorr struct {
	Dia         string // o dia original da regra
	Inicio      time.Time
	Fim         *time.Time
	Titulo      *string
	ConcluidoEm *time.Time
	Resultado   string
}

// carregarExcecoes lê as exceções das séries cujo dia original está entre de e ate, ou cujo novo início cai em [de, ate+1).
func carregarExcecoes(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, de, ate string) (map[uuid.UUID]map[string]excecao, error) {
	out := map[uuid.UUID]map[string]excecao{}
	if len(ids) == 0 {
		return out, nil
	}
	// O novo início é comparado com instantes de Brasília (meia-noite local), não com a data convertida pelo fuso da sessão.
	ini, err1 := meiaNoite(de)
	fim, err2 := meiaNoite(ate)
	if err1 != nil || err2 != nil {
		return nil, apperr.InvalidMsg("intervalo de exceções inválido")
	}
	rows, err := tx.Query(ctx, `SELECT item_id, ocorrencia::text, acao, inicio, fim, titulo, concluido_em, resultado FROM agenda_excecoes
		WHERE item_id = ANY($1) AND (ocorrencia BETWEEN $2::date AND $3::date OR (inicio >= $4 AND inicio < $5))`, ids, de, ate, ini, fim.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var dia string
		var e excecao
		if err := rows.Scan(&id, &dia, &e.Acao, &e.Inicio, &e.Fim, &e.Titulo, &e.ConcluidoEm, &e.Resultado); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]excecao{}
		}
		out[id][dia] = e
	}
	return out, rows.Err()
}

// todasExcecoes lê todas as exceções de uma série.
func todasExcecoes(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]excecao, error) {
	m, err := carregarExcecoes(ctx, tx, []uuid.UUID{id}, "0001-01-01", "9999-12-30")
	return m[id], err
}

// expandir gera as ocorrências da série cujo dia original está entre de e ate (AAAA-MM-DD), com as exceções aplicadas.
// A ocorrência cancelada some; a alterada leva o início, o fim, o título e a conclusão da exceção.
func expandir(regra Regra, inicio time.Time, fim *time.Time, exc map[string]excecao, de, ate string) []ocorr {
	var dur time.Duration
	if fim != nil {
		dur = fim.Sub(inicio)
	}
	monta := func(dia string, t time.Time) (ocorr, bool) {
		o := ocorr{Dia: dia, Inicio: t}
		if fim != nil {
			f := t.Add(dur)
			o.Fim = &f
		}
		e, tem := exc[dia]
		if !tem {
			return o, true
		}
		if e.Acao == acaoCancelada {
			return o, false
		}
		if e.Inicio != nil {
			o.Inicio = *e.Inicio
			if e.Fim == nil && fim != nil {
				f := e.Inicio.Add(dur)
				o.Fim = &f
			}
		}
		if e.Fim != nil {
			o.Fim = e.Fim
		}
		o.Titulo, o.ConcluidoEm, o.Resultado = e.Titulo, e.ConcluidoEm, e.Resultado
		return o, true
	}
	out := []ocorr{}
	gerados := map[string]bool{}
	for _, t := range regra.Ocorrencias(inicio, de, ate, maxPorSerie) {
		dia := br.DataEm(t)
		gerados[dia] = true
		if o, ok := monta(dia, t); ok {
			out = append(out, o)
		}
	}
	// A ocorrência movida de um dia fora do intervalo para dentro dele.
	for dia, e := range exc {
		if e.Acao == acaoAlterada && e.Inicio != nil && !gerados[dia] && (dia < de || dia > ate) {
			d, ok := br.DataISO(dia)
			if !ok {
				continue
			}
			if o, ok := monta(dia, naHora(d, inicio)); ok {
				out = append(out, o)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Inicio.Before(out[j].Inicio) })
	return out
}

// naOcorrencia devolve o item (a série) como a ocorrência o.
func (it AgendaItem) naOcorrencia(o ocorr, hoje string, agora time.Time) AgendaItem {
	it.Ocorrencia = o.Dia
	it.Inicio, it.Fim = o.Inicio, o.Fim
	it.Dia = diaDe(o.Inicio)
	it.ConcluidoEm = o.ConcluidoEm
	it.Concluido = o.ConcluidoEm != nil
	if !it.Ocupado {
		if o.Titulo != nil {
			it.Titulo = *o.Titulo
		}
		it.Resultado = o.Resultado
		it.Link = "/agenda?item=" + it.ID + "&ocorrencia=" + o.Dia
	}
	calculaAtraso(&it, hoje, agora)
	return it
}

// expandirSeries troca, na lista, cada série repetida pelas ocorrências do intervalo. Item sem repetição passa igual.
// Em «abertos», só as ocorrências ainda não concluídas dos últimos janelaAbertos dias até o fim do intervalo.
func expandirSeries(ctx context.Context, tx pgx.Tx, itens []AgendaItem, abertos bool, de, ate time.Time, hoje string, agora time.Time) ([]AgendaItem, error) {
	ids := []uuid.UUID{}
	for _, it := range itens {
		if it.Repetir != "" {
			ids = append(ids, uuid.MustParse(it.ID))
		}
	}
	if len(ids) == 0 {
		return itens, nil
	}
	deOrig, ateOrig := de.AddDate(0, 0, -folgaDias).Format(time.DateOnly), ate.AddDate(0, 0, folgaDias).Format(time.DateOnly)
	if abertos {
		deOrig, ateOrig = ate.AddDate(0, 0, -janelaAbertos).Format(time.DateOnly), ate.Format(time.DateOnly)
	}
	exc, err := carregarExcecoes(ctx, tx, ids, deOrig, ateOrig)
	if err != nil {
		return nil, err
	}
	fimExcl := ate.AddDate(0, 0, 1)
	out := make([]AgendaItem, 0, len(itens))
	for _, it := range itens {
		if it.Repetir == "" {
			out = append(out, it)
			continue
		}
		regra, err := ParseRegra(it.Repetir)
		if err != nil {
			slog.WarnContext(ctx, "agenda: regra de repetição inválida", "item", it.ID, "err", err)
			continue
		}
		for _, o := range expandir(regra, it.Inicio, it.Fim, exc[uuid.MustParse(it.ID)], deOrig, ateOrig) {
			fim := o.Inicio
			if o.Fim != nil {
				fim = *o.Fim
			}
			if !o.Inicio.Before(fimExcl) {
				continue
			}
			if abertos && (o.ConcluidoEm != nil || o.Dia < deOrig) {
				continue
			}
			if !abertos && fim.Before(de) {
				continue
			}
			out = append(out, it.naOcorrencia(o, hoje, agora))
		}
	}
	return out, nil
}

// obterOcorrencia devolve a ocorrência do dia original informado.
func obterOcorrencia(ctx context.Context, tx pgx.Tx, id, quem uuid.UUID, dia string) (AgendaItem, error) {
	it, err := obter(ctx, tx, id, quem)
	if err != nil || it.Repetir == "" {
		return it, err
	}
	regra, err := ParseRegra(it.Repetir)
	if err != nil {
		return it, err
	}
	exc, err := todasExcecoes(ctx, tx, id)
	if err != nil {
		return it, err
	}
	for _, o := range expandir(regra, it.Inicio, it.Fim, exc, dia, dia) {
		if o.Dia == dia {
			return it.naOcorrencia(o, br.Hoje(), time.Now()), nil
		}
	}
	return it, nil
}

// ocorrenciaValida confere o dia (AAAA-MM-DD) como ocorrência não cancelada da série e devolve o início dela.
func ocorrenciaValida(atual AgendaItem, regra Regra, exc map[string]excecao, dia string) (time.Time, error) {
	d, ok := br.DataISO(dia)
	if !ok {
		return time.Time{}, apperr.Invalid(map[string]string{"ocorrencia": "Informe o dia da ocorrência (AAAA-MM-DD)."})
	}
	if regra.Indice(atual.Inicio, dia) < 0 {
		return time.Time{}, apperr.Invalid(map[string]string{"ocorrencia": "Esse dia não é uma ocorrência da repetição."})
	}
	t := naHora(d, atual.Inicio)
	if e, ok := exc[dia]; ok {
		if e.Acao == acaoCancelada {
			return time.Time{}, apperr.NotFound("Ocorrência da agenda")
		}
		if e.Inicio != nil {
			t = *e.Inicio
		}
	}
	return t, nil
}

func gravaExcecao(ctx context.Context, tx pgx.Tx, item uuid.UUID, dia, acao string, inicio, fim *time.Time, titulo *string, concluido bool, resultado string) error {
	if acao == acaoCancelada {
		_, err := tx.Exec(ctx, `INSERT INTO agenda_excecoes (tenant_id, item_id, ocorrencia, acao) VALUES (app_tenant(), $1, $2::date, 'cancelada')
			ON CONFLICT (item_id, ocorrencia) DO UPDATE SET acao = 'cancelada', inicio = NULL, fim = NULL, titulo = NULL, concluido_em = NULL, resultado = '', updated_at = now()`, item, dia)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO agenda_excecoes (tenant_id, item_id, ocorrencia, acao, inicio, fim, titulo, concluido_em, resultado)
		VALUES (app_tenant(), $1, $2::date, 'alterada', $3, $4, $5, CASE WHEN $6 THEN now() END, $7)
		ON CONFLICT (item_id, ocorrencia) DO UPDATE SET acao = 'alterada', inicio = coalesce($3, agenda_excecoes.inicio), fim = coalesce($4, agenda_excecoes.fim),
			titulo = coalesce($5, agenda_excecoes.titulo), concluido_em = CASE WHEN $6 THEN coalesce(agenda_excecoes.concluido_em, now()) ELSE agenda_excecoes.concluido_em END,
			resultado = CASE WHEN $6 THEN $7 ELSE agenda_excecoes.resultado END, updated_at = now()`, item, dia, inicio, fim, titulo, concluido, resultado)
	return err
}

// ---------- Escopo da edição, da exclusão e da conclusão ----------

func escopoValido(esc string) (string, error) {
	switch esc {
	case "", EscopoTodas:
		return EscopoTodas, nil
	case EscopoSoEsta, EscopoEstaEProximas:
		return esc, nil
	}
	return "", apperr.Invalid(map[string]string{"escopo": "Use «so_esta», «esta_e_proximas» ou «todas»."})
}

// alterarRecorrente muda um item com repetição (ou o que passa a repetir) conforme o escopo e devolve o item resultante.
func (s *Service) alterarRecorrente(ctx context.Context, tx pgx.Tx, atual AgendaItem, dono uuid.UUID, in AgendaItemAlteracao) (AgendaItem, error) {
	id := uuid.MustParse(atual.ID)
	escopo, err := escopoValido(in.Escopo)
	if err != nil {
		return AgendaItem{}, err
	}
	novaStr := atual.Repetir
	if in.Repetir != nil {
		novaStr = ""
		if strings.TrimSpace(*in.Repetir) != "" {
			r, err := ParseRegra(*in.Repetir)
			if err != nil {
				return AgendaItem{}, err
			}
			novaStr = r.String()
		}
	}
	var regra Regra
	var exc map[string]excecao
	if atual.Repetir != "" {
		if regra, err = ParseRegra(atual.Repetir); err != nil {
			return AgendaItem{}, err
		}
		if exc, err = todasExcecoes(ctx, tx, id); err != nil {
			return AgendaItem{}, err
		}
	}
	if atual.Repetir == "" && escopo != EscopoTodas {
		return AgendaItem{}, apperr.Invalid(map[string]string{"escopo": "O item não repete."})
	}
	lembretes := atual.Lembretes
	if in.Lembretes != nil {
		lembretes = *in.Lembretes
	}
	var primeiraOcorrencia time.Time
	if atual.Repetir != "" && (escopo != EscopoTodas || in.Ocorrencia != "") {
		if primeiraOcorrencia, err = ocorrenciaValida(atual, regra, exc, in.Ocorrencia); err != nil {
			return AgendaItem{}, err
		}
	}
	if escopo == EscopoEstaEProximas && regra.Indice(atual.Inicio, in.Ocorrencia) == 0 {
		escopo = EscopoTodas // a primeira ocorrência: a série inteira
	}

	switch escopo {
	case EscopoSoEsta:
		if in.Descricao != nil || in.Local != nil || in.DiaTodo != nil || in.LojaID != nil || in.Visibilidade != nil || in.PessoaID != nil || in.Lembretes != nil || in.Repetir != nil {
			return AgendaItem{}, apperr.Invalid(map[string]string{"escopo": "Para alterar, selecione «Este e os próximos» ou «Todos»."})
		}
		var titulo *string
		if in.Titulo != nil {
			t := strings.TrimSpace(*in.Titulo)
			if t == "" || utf8.RuneCountInString(t) > 160 {
				return AgendaItem{}, apperr.Invalid(map[string]string{"titulo": "Informe o título (até 160 caracteres)."})
			}
			titulo = &t
		}
		ini, fim := in.Inicio, in.Fim
		efetivoIni := primeiraOcorrencia
		if ini != nil {
			efetivoIni = *ini
			if atual.DiaTodo {
				m, _ := normaliza(*ini, nil, true)
				ini, efetivoIni = &m, m
			}
			if fim == nil && atual.Fim != nil && !atual.DiaTodo && !in.SemFim {
				f := ini.Add(atual.Fim.Sub(atual.Inicio))
				fim = &f
			}
		}
		if fim != nil && fim.Before(efetivoIni) {
			return AgendaItem{}, apperr.Invalid(map[string]string{"fim": "O fim não pode ser anterior ao início."})
		}
		if err := gravaExcecao(ctx, tx, id, in.Ocorrencia, acaoAlterada, ini, fim, titulo, false, ""); err != nil {
			return AgendaItem{}, err
		}
		if err := reagendarSerie(ctx, tx, id); err != nil {
			return AgendaItem{}, err
		}
		if err := audit.Log(ctx, tx, "agenda_item", id, "alterado", map[string]any{"titulo": atual.Titulo, "escopo": escopo, "ocorrencia": in.Ocorrencia}); err != nil {
			return AgendaItem{}, err
		}
		return obterOcorrencia(ctx, tx, id, dono, in.Ocorrencia)

	case EscopoEstaEProximas:
		mae, filha, err := regra.Dividir(atual.Inicio, in.Ocorrencia)
		if err != nil {
			return AgendaItem{}, err
		}
		// A série nova nasce no dia ORIGINAL da ocorrência (não no instante para onde ela tenha sido movida); o início do formulário, se vier, vale por cima.
		dia := br.DataISOOu(in.Ocorrencia, time.Time{})
		base := atual
		base.Inicio = naHora(dia, atual.Inicio)
		if atual.Fim != nil {
			f := base.Inicio.Add(atual.Fim.Sub(atual.Inicio))
			base.Fim = &f
		}
		e, _ := mesclaAlteracao(base, in)
		e.Repetir = filha.String()
		if in.Repetir == nil { // só a data mudou: a série nova segue o dia escolhido, não o da ocorrência de origem
			e.Repetir = acompanharInicio(e.Repetir, atual.Inicio, base.Inicio, e.Inicio)
			e.Repetir = regraGravada(e.Repetir, e.Inicio)
		} else {
			e.Repetir = novaStr
			if nova, err := ParseRegra(novaStr); err == nil { // vazio: deixa de repetir
				e.Repetir = nova.aPartirDe(regra, filha).semEncolher(e.Inicio).String()
			}
		}
		// A série nova é gravada pelo mesmo caminho de todo item da Agenda (AG-07b); os lembretes seguem os do item de origem.
		if lembretes == nil {
			lembretes = []AgendaLembrete{}
		}
		e.Lembretes = lembretes
		novo, err := GravarItemTx(ctx, tx, dono, e)
		if err != nil {
			return AgendaItem{}, err
		}
		// Quem foi convidado ou recebeu a tarefa segue nas ocorrências da série nova, com a resposta que já deu (AG-08).
		if _, err := tx.Exec(ctx, `INSERT INTO agenda_participantes (tenant_id, item_id, user_id, papel, resposta, respondido_em, convidado_por)
			SELECT app_tenant(), $2, user_id, papel, resposta, respondido_em, convidado_por FROM agenda_participantes WHERE item_id = $1`, id, novo); err != nil {
			return AgendaItem{}, err
		}
		inicio, _ := normaliza(e.Inicio, e.Fim, e.DiaTodo)
		if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET rrule = $2, updated_at = now() WHERE id = $1`, id, mae.String()); err != nil {
			return AgendaItem{}, err
		}
		// As exceções dos dias seguintes passam para a série nova, a não ser que a regra ou o dia de início tenham mudado (aí não valem mais).
		if e.Repetir == filha.String() && diaDe(inicio) == in.Ocorrencia {
			_, err = tx.Exec(ctx, `UPDATE agenda_excecoes SET item_id = $2, updated_at = now() WHERE item_id = $1 AND ocorrencia > $3::date`, id, novo, in.Ocorrencia)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM agenda_excecoes WHERE item_id = $1 AND ocorrencia > $2::date`, id, in.Ocorrencia)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM agenda_excecoes WHERE item_id = $1 AND ocorrencia = $2::date`, id, in.Ocorrencia)
		}
		if err != nil {
			return AgendaItem{}, err
		}
		if err := reagendarSerie(ctx, tx, id); err != nil {
			return AgendaItem{}, err
		}
		if err := audit.Log(ctx, tx, "agenda_item", id, "serie_dividida", map[string]any{"titulo": atual.Titulo, "a_partir_de": in.Ocorrencia, "nova_serie": novo.String()}); err != nil {
			return AgendaItem{}, err
		}
		return obter(ctx, tx, novo, dono)
	}

	// Todas: a série inteira. A ocorrência informada leva o início e a série anda junto (mesma distância).
	in2 := in
	if atual.Repetir != "" && in.Ocorrencia != "" && in.Inicio != nil {
		novoIni := atual.Inicio.Add(in.Inicio.Sub(primeiraOcorrencia))
		in2.Inicio = &novoIni
		if in.Fim != nil {
			f := novoIni.Add(in.Fim.Sub(*in.Inicio))
			in2.Fim = &f
		}
	}
	e, _ := mesclaAlteracao(atual, in2)
	e.Repetir = novaStr
	if in.Repetir == nil { // o dia que a regra tirava do início acompanha o início novo (valida o recoloca, se for o caso)
		e.Repetir = acompanharInicio(novaStr, atual.Inicio, atual.Inicio, e.Inicio)
	}
	if err := valida(&e); err != nil {
		return AgendaItem{}, err
	}
	if err := conferir(ctx, tx, in.LojaID, in.PessoaID, "", nil); err != nil {
		return AgendaItem{}, err
	}
	inicio, fim := normaliza(e.Inicio, e.Fim, e.DiaTodo)
	if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET titulo = $2, descricao = $3, local = $4, inicio = $5, fim = $6, dia_todo = $7, loja_id = $8, visibilidade = $9, pessoa_id = $10, rrule = $11,
		concluido_em = CASE WHEN $11 <> '' THEN NULL ELSE concluido_em END, concluido_por = CASE WHEN $11 <> '' THEN NULL ELSE concluido_por END, updated_at = now() WHERE id = $1`,
		id, e.Titulo, strings.TrimSpace(e.Descricao), strings.TrimSpace(e.Local), inicio, fim, e.DiaTodo, e.LojaID, e.Visibilidade, e.PessoaID, e.Repetir); err != nil {
		return AgendaItem{}, err
	}
	if e.Repetir != atual.Repetir || diaDe(inicio) != diaDe(atual.Inicio) {
		if _, err := tx.Exec(ctx, `DELETE FROM agenda_excecoes WHERE item_id = $1`, id); err != nil {
			return AgendaItem{}, err
		}
	}
	if err := regravarLembretesItem(ctx, tx, id, dono, inicio, e.DiaTodo, e.Repetir, lembretes); err != nil {
		return AgendaItem{}, err
	}
	if err := audit.Log(ctx, tx, "agenda_item", id, "alterado", map[string]any{"titulo": e.Titulo, "escopo": EscopoTodas}); err != nil {
		return AgendaItem{}, err
	}
	return obter(ctx, tx, id, dono)
}

// excluirNaSerie trata a exclusão com escopo numa série repetida. feito = false: o chamador exclui a série inteira.
func excluirNaSerie(ctx context.Context, tx pgx.Tx, atual AgendaItem, escopo, ocorrencia string) (bool, error) {
	escopo, err := escopoValido(escopo)
	if err != nil || escopo == EscopoTodas {
		return false, err
	}
	id := uuid.MustParse(atual.ID)
	regra, err := ParseRegra(atual.Repetir)
	if err != nil {
		return false, err
	}
	exc, err := todasExcecoes(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if _, err := ocorrenciaValida(atual, regra, exc, ocorrencia); err != nil {
		return false, err
	}
	if escopo == EscopoEstaEProximas {
		if regra.Indice(atual.Inicio, ocorrencia) == 0 {
			return false, nil // da primeira em diante é a série toda
		}
		mae, _, err := regra.Dividir(atual.Inicio, ocorrencia)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE agenda_itens SET rrule = $2, updated_at = now() WHERE id = $1`, id, mae.String()); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agenda_excecoes WHERE item_id = $1 AND ocorrencia >= $2::date`, id, ocorrencia); err != nil {
			return false, err
		}
	} else if err := gravaExcecao(ctx, tx, id, ocorrencia, acaoCancelada, nil, nil, nil, false, ""); err != nil {
		return false, err
	}
	if err := reagendarSerie(ctx, tx, id); err != nil {
		return false, err
	}
	return true, audit.Log(ctx, tx, "agenda_item", id, "excluido", map[string]any{"titulo": atual.Titulo, "escopo": escopo, "ocorrencia": ocorrencia})
}

// concluirOcorrencia conclui (ou reabre) só uma ocorrência de uma tarefa ou retorno repetido.
func concluirOcorrencia(ctx context.Context, tx pgx.Tx, atual AgendaItem, dono uuid.UUID, concluir bool, resultado, ocorrencia string) (AgendaItem, error) {
	id := uuid.MustParse(atual.ID)
	regra, err := ParseRegra(atual.Repetir)
	if err != nil {
		return AgendaItem{}, err
	}
	exc, err := todasExcecoes(ctx, tx, id)
	if err != nil {
		return AgendaItem{}, err
	}
	if _, err := ocorrenciaValida(atual, regra, exc, ocorrencia); err != nil {
		return AgendaItem{}, err
	}
	if concluir {
		if err := gravaExcecao(ctx, tx, id, ocorrencia, acaoAlterada, nil, nil, nil, true, resultado); err != nil {
			return AgendaItem{}, err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE agenda_excecoes SET concluido_em = NULL, resultado = '', updated_at = now() WHERE item_id = $1 AND ocorrencia = $2::date`, id, ocorrencia); err != nil {
			return AgendaItem{}, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agenda_excecoes WHERE item_id = $1 AND ocorrencia = $2::date AND acao = 'alterada' AND inicio IS NULL AND fim IS NULL AND titulo IS NULL`, id, ocorrencia); err != nil {
			return AgendaItem{}, err
		}
	}
	if err := reagendarSerie(ctx, tx, id); err != nil {
		return AgendaItem{}, err
	}
	acao := map[bool]string{true: "concluido", false: "reaberto"}[concluir]
	if err := audit.Log(ctx, tx, "agenda_item", id, acao, map[string]any{"titulo": atual.Titulo, "ocorrencia": ocorrencia}); err != nil {
		return AgendaItem{}, err
	}
	return obterOcorrencia(ctx, tx, id, dono, ocorrencia)
}

// ---------- Lembretes da série ----------
// Cada lembrete da série vale para UMA ocorrência (agenda_lembretes.ocorrencia) e o que já saiu fica registrado por (antes_min, canal,
// ocorrencia): assim, mudar a série entre dois avisos da mesma ocorrência refaz só o que falta, sem repetir o que já saiu. O agendador
// (avancarSerie), depois do último aviso da ocorrência, agenda o da seguinte; um aviso cuja hora passou (servidor fora do ar), mas
// cuja ocorrência ainda não começou, sai atrasado, uma vez só.

type chaveAviso struct {
	antes      int
	canal      string
	ocorrencia int64
}

// regravarLembretesItem troca os lembretes do item: o de data única como sempre; o da série, pelos da próxima ocorrência.
func regravarLembretesItem(ctx context.Context, tx pgx.Tx, item, user uuid.UUID, inicio time.Time, diaTodo bool, rrule string, ls []AgendaLembrete) error {
	if rrule == "" {
		return regravarLembretes(ctx, tx, item, user, inicio, diaTodo, ls)
	}
	return refazerSerie(ctx, tx, item, user, ls, true)
}

// reagendarSerie refaz os lembretes pendentes da série com a configuração atual (muda uma exceção, uma regra…).
func reagendarSerie(ctx context.Context, tx pgx.Tx, item uuid.UUID) error {
	var user uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT dono_id FROM agenda_itens WHERE id = $1 AND deleted_at IS NULL AND rrule <> ''`, item).Scan(&user); err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT antes_min, canal FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca ORDER BY antes_min, canal`, item)
	if err != nil {
		return err
	}
	ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AgendaLembrete, error) {
		var l AgendaLembrete
		err := r.Scan(&l.AntesMin, &l.Canal)
		return l, err
	})
	if err != nil {
		return err
	}
	return refazerSerie(ctx, tx, item, user, ls, false)
}

// refazerSerie apaga os avisos pendentes, guarda os que já saíram (só os da ocorrência mais recente) e semeia o que falta.
// explicito: a lista veio de uma edição; os avisos já enviados de uma antecedência/canal que saiu da lista são esquecidos.
func refazerSerie(ctx context.Context, tx pgx.Tx, item, user uuid.UUID, ls []AgendaLembrete, explicito bool) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca AND disparado_em IS NULL`, item); err != nil {
		return err
	}
	if explicito {
		manter := map[AgendaLembrete]bool{}
		for _, l := range ls {
			manter[l] = true
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT antes_min, canal FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca`, item)
		if err != nil {
			return err
		}
		sai, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AgendaLembrete, error) {
			var l AgendaLembrete
			err := r.Scan(&l.AntesMin, &l.Canal)
			return l, err
		})
		if err != nil {
			return err
		}
		for _, l := range sai {
			if !manter[l] {
				if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca AND antes_min = $2 AND canal = $3`, item, l.AntesMin, l.Canal); err != nil {
					return err
				}
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca AND ocorrencia < (SELECT max(ocorrencia) FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca)`, item); err != nil {
		return err
	}
	return semearSerie(ctx, tx, item, user, ls)
}

// avancarSerie, depois de um aviso, agenda o da próxima ocorrência quando não resta aviso pendente da atual.
func avancarSerie(ctx context.Context, tx pgx.Tx, item uuid.UUID) error {
	var pendente bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca AND disparado_em IS NULL)`, item).Scan(&pendente); err != nil || pendente {
		return err
	}
	return reagendarSerie(ctx, tx, item)
}

// aindaVale diz se a ocorrência ainda não acabou o bastante para valer um aviso (a com hora, até começar; a de dia todo, até o fim do dia).
func aindaVale(inicio time.Time, diaTodo bool, agora time.Time) bool {
	if !diaTodo {
		return inicio.After(agora)
	}
	l := inicio.In(br.Fuso)
	return time.Date(l.Year(), l.Month(), l.Day()+1, 0, 0, 0, 0, br.Fuso).After(agora)
}

// semearSerie grava os avisos que faltam da primeira ocorrência que ainda vale (não concluída, não cancelada), pulando os (antecedência,
// canal) dela que já saíram.
func semearSerie(ctx context.Context, tx pgx.Tx, item, user uuid.UUID, ls []AgendaLembrete) error {
	if len(ls) == 0 {
		return nil
	}
	var inicio time.Time
	var fim *time.Time
	var diaTodo bool
	var rrule string
	if err := tx.QueryRow(ctx, `SELECT inicio, fim, dia_todo, rrule FROM agenda_itens WHERE id = $1 AND deleted_at IS NULL`, item).Scan(&inicio, &fim, &diaTodo, &rrule); err != nil {
		return err
	}
	regra, err := ParseRegra(rrule)
	if err != nil {
		return err
	}
	exc, err := todasExcecoes(ctx, tx, item)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT antes_min, canal, ocorrencia FROM agenda_lembretes WHERE item_id = $1 AND NOT soneca AND ocorrencia IS NOT NULL`, item)
	if err != nil {
		return err
	}
	ja := map[chaveAviso]bool{}
	for rows.Next() {
		var c chaveAviso
		var oc time.Time
		if err := rows.Scan(&c.antes, &c.canal, &oc); err != nil {
			rows.Close()
			return err
		}
		c.ocorrencia = oc.UnixMicro()
		ja[c] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	agora := time.Now()
	de := agora.In(br.Fuso).AddDate(0, 0, -2).Format(time.DateOnly)
	ate := agora.In(br.Fuso).AddDate(0, 0, horizonteDias).Format(time.DateOnly)
	for _, o := range expandir(regra, inicio, fim, exc, de, ate) {
		if o.ConcluidoEm != nil || !aindaVale(o.Inicio, diaTodo, agora) {
			continue
		}
		faltam := []AgendaLembrete{}
		for _, l := range ls {
			if !ja[chaveAviso{l.AntesMin, l.Canal, o.Inicio.UnixMicro()}] {
				faltam = append(faltam, l)
			}
		}
		if len(faltam) == 0 {
			continue
		}
		oc := o.Inicio
		return inserirLembretes(ctx, tx, item, user, horaDoAviso(o.Inicio, diaTodo), faltam, &oc)
	}
	return nil
}
