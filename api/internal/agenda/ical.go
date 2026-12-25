package agenda

import (
	"bytes"
	"strings"
	"time"
	"unicode/utf8"

	"nitrous/api/internal/platform/br"
)

// Gerador de iCalendar (RFC 5545) do feed «Assinar no meu calendário» (AGE-01). Escrito aqui porque é pequeno: só VEVENT, sem
// recorrência: a série da Agenda entra como um VEVENT por ocorrência da janela. O horário vai em America/Sao_Paulo (sem horário de
// verão desde 2019, então um VTIMEZONE de um bloco só basta).

const (
	icalProdID    = "-//Nitrous ERP//Agenda//PT-BR"
	icalTZID      = "America/Sao_Paulo"
	icalUIDSufixo = "@agenda.nitrous"
	icalLimite    = 75 // octetos por linha, sem contar o CRLF
)

// eventoIcal é um item já pronto para o feed.
type eventoIcal struct {
	UID       string
	Resumo    string
	Descricao string
	Local     string
	Inicio    time.Time
	Fim       *time.Time
	Dia       string // AAAA-MM-DD de Brasília; usado quando DiaTodo
	DiaTodo   bool
	Concluido bool
}

// escaparTexto aplica o escape de valores TEXT: barra, ponto e vírgula, vírgula e quebra de linha. Controles somem.
func escaparTexto(s string) string {
	s = strings.Map(func(r rune) rune {
		if (r < 0x20 && r != '\n' && r != '\r') || r == 0x7f {
			return -1
		}
		return r
	}, s)
	return strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`).Replace(s)
}

// dobrar escreve a linha com CRLF, quebrando em 75 octetos (as linhas seguintes começam com um espaço, que conta). Nunca corta no
// meio de um caractere UTF-8.
func dobrar(b *bytes.Buffer, linha string) {
	limite := icalLimite
	for len(linha) > limite {
		corte := limite
		for corte > 0 && !utf8.RuneStart(linha[corte]) {
			corte--
		}
		b.WriteString(linha[:corte])
		b.WriteString("\r\n ")
		linha = linha[corte:]
		limite = icalLimite - 1
	}
	b.WriteString(linha)
	b.WriteString("\r\n")
}

// gerarIcal monta o calendário. agora vira o DTSTAMP de todos os eventos.
func gerarIcal(nome string, agora time.Time, eventos []eventoIcal) []byte {
	var b bytes.Buffer
	linha := func(s string) { dobrar(&b, s) }
	linha("BEGIN:VCALENDAR")
	linha("VERSION:2.0")
	linha("PRODID:" + icalProdID)
	linha("CALSCALE:GREGORIAN")
	linha("METHOD:PUBLISH")
	linha("X-WR-CALNAME:" + escaparTexto(nome))
	linha("X-WR-TIMEZONE:" + icalTZID)
	linha("REFRESH-INTERVAL;VALUE=DURATION:PT1H")
	linha("X-PUBLISHED-TTL:PT1H")
	linha("BEGIN:VTIMEZONE")
	linha("TZID:" + icalTZID)
	linha("BEGIN:STANDARD")
	linha("DTSTART:19700101T000000")
	linha("TZOFFSETFROM:-0300")
	linha("TZOFFSETTO:-0300")
	linha("TZNAME:-03")
	linha("END:STANDARD")
	linha("END:VTIMEZONE")
	stamp := agora.UTC().Format("20060102T150405Z")
	for _, e := range eventos {
		linha("BEGIN:VEVENT")
		linha("UID:" + e.UID)
		linha("DTSTAMP:" + stamp)
		transp := "OPAQUE"
		if e.DiaTodo {
			transp = "TRANSPARENT"
			dia, ok := br.DataISOEm(e.Dia, br.Fuso)
			if !ok {
				dia = e.Inicio.In(br.Fuso)
			}
			linha("DTSTART;VALUE=DATE:" + dia.Format("20060102"))
			linha("DTEND;VALUE=DATE:" + dia.AddDate(0, 0, 1).Format("20060102")) // o fim de um dia inteiro é exclusivo
		} else {
			linha("DTSTART;TZID=" + icalTZID + ":" + e.Inicio.In(br.Fuso).Format("20060102T150405"))
			if e.Fim != nil && e.Fim.After(e.Inicio) {
				linha("DTEND;TZID=" + icalTZID + ":" + e.Fim.In(br.Fuso).Format("20060102T150405"))
			}
		}
		linha("SUMMARY:" + escaparTexto(e.Resumo))
		if e.Descricao != "" {
			linha("DESCRIPTION:" + escaparTexto(e.Descricao))
		}
		if e.Local != "" {
			linha("LOCATION:" + escaparTexto(e.Local))
		}
		if e.Concluido {
			linha("STATUS:CONFIRMED")
		}
		linha("TRANSP:" + transp)
		linha("END:VEVENT")
	}
	linha("END:VCALENDAR")
	return b.Bytes()
}

var prefixoTipoIcal = map[string]string{TipoTarefa: "Tarefa: ", TipoLembrete: "Lembrete: ", TipoRetorno: "Retorno: "}

// uidDoFeed identifica o evento no calendário de quem assina (a mesma chave do «chaveItem» da tela: item e ocorrência). Na série, o dia
// é o ORIGINAL da ocorrência, que não muda quando ela é movida; item sem repetição leva só o id.
func uidDoFeed(it AgendaItem) string {
	if it.Ocorrencia == "" {
		return it.ID + icalUIDSufixo
	}
	return it.ID + "-" + strings.ReplaceAll(it.Ocorrencia, "-", "") + icalUIDSufixo
}

// eventosDoFeed converte os itens da Agenda em eventos. Só vão título, descrição, local, o nome do cliente e o horário: nada de valor,
// documento ou telefone. O item que vem repetido (o que atravessa as duas faixas da consulta) entra uma vez.
func eventosDoFeed(itens []AgendaItem) []eventoIcal {
	out := make([]eventoIcal, 0, len(itens))
	vistos := make(map[string]bool, len(itens))
	for _, it := range itens {
		uid := uidDoFeed(it)
		if vistos[uid] {
			continue
		}
		vistos[uid] = true
		resumo := prefixoTipoIcal[it.Tipo] + it.Titulo
		if it.Concluido {
			resumo = "✓ " + resumo
		}
		partes := []string{}
		if it.Subtitulo != "" {
			partes = append(partes, it.Subtitulo)
		}
		if it.PessoaNome != "" {
			partes = append(partes, "Cliente: "+it.PessoaNome)
		}
		if it.Descricao != "" {
			partes = append(partes, it.Descricao)
		}
		if it.Resultado != "" {
			partes = append(partes, "Resultado: "+it.Resultado)
		}
		out = append(out, eventoIcal{UID: uid, Resumo: resumo, Descricao: strings.Join(partes, "\n"), Local: it.Local,
			Inicio: it.Inicio, Fim: it.Fim, Dia: it.Dia, DiaTodo: it.DiaTodo, Concluido: it.Concluido})
	}
	return out
}
