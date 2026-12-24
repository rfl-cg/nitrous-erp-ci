package agenda

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"nitrous/api/internal/platform/br"
)

func TestIcalEscapaTexto(t *testing.T) {
	got := escaparTexto("Reunião: café, pão; a\\b\nlinha 2\r\nlinha 3\x00")
	want := `Reunião: café\, pão\; a\\b\nlinha 2\nlinha 3`
	if got != want {
		t.Fatalf("escaparTexto = %q, queria %q", got, want)
	}
}

func TestIcalDobraEm75OctetosSemCortarCaractere(t *testing.T) {
	longa := "DESCRIPTION:" + strings.Repeat("ação é bom, ", 30)
	var b strings.Builder
	saida := gerarIcal("x", time.Now(), []eventoIcal{{UID: "u@x", Resumo: longa, Inicio: time.Now()}})
	for _, l := range strings.Split(strings.TrimSuffix(string(saida), "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("linha com %d octetos: %q", len(l), l)
		}
		if !utf8.ValidString(l) {
			t.Fatalf("caractere cortado: %q", l)
		}
		b.WriteString(strings.TrimPrefix(l, " ")) // desdobrar: remove o espaço da continuação
	}
	desdobrado := b.String()
	if !strings.Contains(desdobrado, "SUMMARY:"+escaparTexto(longa)) {
		t.Fatal("o texto desdobrado não bate com o original")
	}
}

func TestIcalDiaInteiroEHoraComFuso(t *testing.T) {
	ini := time.Date(2026, 12, 10, 14, 30, 0, 0, br.Fuso)
	fim := ini.Add(time.Hour)
	dia := time.Date(2026, 12, 11, 0, 0, 0, 0, br.Fuso)
	saida := string(gerarIcal("Agenda", time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), []eventoIcal{
		{UID: "a@x", Resumo: "Com hora", Inicio: ini, Fim: &fim},
		{UID: "b@x", Resumo: "Dia todo", Inicio: dia, Dia: "2026-12-11", DiaTodo: true},
	}))
	for _, esperado := range []string{
		"BEGIN:VCALENDAR\r\n", "VERSION:2.0\r\n", "TZID:America/Sao_Paulo\r\n", "DTSTAMP:20261203T120000Z\r\n",
		"DTSTART;TZID=America/Sao_Paulo:20261210T143000\r\n", "DTEND;TZID=America/Sao_Paulo:20261210T153000\r\n",
		"DTSTART;VALUE=DATE:20261211\r\n", "DTEND;VALUE=DATE:20261212\r\n", "END:VCALENDAR\r\n",
	} {
		if !strings.Contains(saida, esperado) {
			t.Fatalf("faltou %q em:\n%s", esperado, saida)
		}
	}
	if strings.Contains(strings.ReplaceAll(saida, "\r\n", ""), "\n") {
		t.Fatal("há quebra de linha sem CRLF")
	}
}

func TestIcalEventosDoFeedUIDEstavelENomeDoCliente(t *testing.T) {
	itens := []AgendaItem{{ID: "11111111-1111-4111-8111-111111111111", Tipo: TipoRetorno, Titulo: "Ligar", PessoaNome: "Maria, da Padaria", Inicio: time.Now(), Total: "999,00", Subtitulo: ""}}
	a, b := eventosDoFeed(itens), eventosDoFeed(itens)
	if a[0].UID != b[0].UID || a[0].UID != "11111111-1111-4111-8111-111111111111@agenda.nitrous" {
		t.Fatalf("UID: %q / %q", a[0].UID, b[0].UID)
	}
	if a[0].Resumo != "Retorno: Ligar" || !strings.Contains(a[0].Descricao, "Cliente: Maria, da Padaria") {
		t.Fatalf("evento: %+v", a[0])
	}
	if strings.Contains(string(gerarIcal("x", time.Now(), a)), "999") {
		t.Fatal("valor financeiro no feed")
	}
}

func TestIcalEventosDoFeedUmPorOcorrencia(t *testing.T) {
	const serie, simples = "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	hora := func(d int) time.Time { return time.Date(2026, 12, d, 9, 0, 0, 0, br.Fuso) }
	oc := func(dia string, inicio time.Time) AgendaItem {
		return AgendaItem{ID: serie, Tipo: TipoTarefa, Titulo: "Conferir o caixa", Ocorrencia: dia, Inicio: inicio}
	}
	movida := oc("2026-12-14", hora(16)) // a de 14/12 passou para 16/12
	feita := oc("2026-12-21", hora(21))
	feita.Concluido = true
	ev := eventosDoFeed([]AgendaItem{
		oc("2026-12-07", hora(7)), movida, feita,
		{ID: simples, Tipo: TipoCompromisso, Titulo: "Avulso", Inicio: hora(8)},
		feita, // a mesma ocorrência nas duas faixas da consulta
	})
	uids := []string{}
	for _, e := range ev {
		uids = append(uids, e.UID)
	}
	want := []string{serie + "-20261207@agenda.nitrous", serie + "-20261214@agenda.nitrous", serie + "-20261221@agenda.nitrous", simples + "@agenda.nitrous"}
	if !slices.Equal(uids, want) {
		t.Fatalf("UIDs = %v, queria %v", uids, want)
	}
	if !ev[1].Inicio.Equal(hora(16)) {
		t.Fatalf("a ocorrência movida deve ir na data nova com o UID do dia original: %+v", ev[1])
	}
	if !ev[2].Concluido || ev[2].Resumo != "✓ Tarefa: Conferir o caixa" || ev[0].Concluido {
		t.Fatalf("só a ocorrência concluída leva a marca: %+v / %+v", ev[2], ev[0])
	}
}
