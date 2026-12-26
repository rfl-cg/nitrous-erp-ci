package br

import (
	"time"

	"nitrous/api/internal/platform/apperr"
)

// Fuso é o horário de Brasília. O servidor e o banco rodam em UTC: depois das 21h, em UTC já é o dia seguinte.
var Fuso = carregarFuso()

func carregarFuso() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("BRT", -3*3600)
}

// Hoje devolve a data de hoje em Brasília, no formato das colunas date (AAAA-MM-DD).
func Hoje() string { return DataEm(time.Now()) }

// DataEm devolve a data de t em Brasília (AAAA-MM-DD).
func DataEm(t time.Time) string { return t.In(Fuso).Format(LayoutData) }

// FimDoDia é a meia-noite que encerra o dia de t em Brasília: o prazo «vale até dd/mm» cobre o dia inteiro.
func FimDoDia(t time.Time) time.Time {
	ano, mes, dia := t.In(Fuso).Date()
	return time.Date(ano, mes, dia+1, 0, 0, 0, 0, Fuso)
}

// Local é o horário de Brasília: o único lugar que carrega America/Sao_Paulo (os demais pacotes chamam isto).
func Local() *time.Location { return Fuso }

// LayoutData é o formato das colunas date e dos filtros da API.
const LayoutData = "2006-01-02"

// DataISO lê AAAA-MM-DD (meia-noite em UTC, como as colunas date). O segundo valor diz se o texto era uma data válida.
func DataISO(s string) (time.Time, bool) {
	t, err := DataISOComErro(s)
	return t, err == nil
}

// DataISOEm lê AAAA-MM-DD como meia-noite no fuso loc (o DataISO, que dá meia-noite em UTC, para quem compara com instantes de
// Brasília). O segundo valor diz se o texto era uma data válida.
func DataISOEm(s string, loc *time.Location) (time.Time, bool) {
	t, err := time.ParseInLocation(LayoutData, s, loc)
	return t, err == nil
}

// DataISOEmOu é o DataISOEm que devolve o padrão quando o texto não é uma data válida.
func DataISOEmOu(s string, loc *time.Location, padrao time.Time) time.Time {
	if t, ok := DataISOEm(s, loc); ok {
		return t
	}
	return padrao
}

// HojeEm é o dia de hoje em Brasília como meia-noite no fuso loc (o mesmo valor de DataISOEm(Hoje(), loc), sem passar por texto).
func HojeEm(loc *time.Location) time.Time {
	a, m, d := time.Now().In(Fuso).Date()
	return time.Date(a, m, d, 0, 0, 0, 0, loc)
}

// MsgDataInvalida é a mensagem padrão de data fora do formato.
const MsgDataInvalida = "Data inválida (use AAAA-MM-DD)."

// As três frases de «use AAAA-MM-DD» que as telas e os filtros já dizem hoje (DUP-213): a pessoa lê cada uma como está, então
// o texto não muda; só ganhou dono. Quem não tem texto próprio usa MsgDataInvalida.
const (
	MsgDataFormato   = "Use o formato AAAA-MM-DD."
	MsgDataCurta     = "Use AAAA-MM-DD."
	MsgDataNoFormato = "Use a data no formato AAAA-MM-DD."
)

// ParseData lê AAAA-MM-DD; se inválida, registra MsgDataInvalida no campo.
func ParseData(f apperr.Fields, campo, s string) (time.Time, bool) {
	return ParseDataMsg(f, campo, s, MsgDataInvalida)
}

// ParseDataMsg é o ParseData com a mensagem do chamador (telas antigas têm textos próprios que não mudam).
func ParseDataMsg(f apperr.Fields, campo, s, msg string) (time.Time, bool) {
	t, ok := DataISO(s)
	if !ok {
		f.Add(campo, msg)
	}
	return t, ok
}

// PeriodoAceito confere o «de/até» opcional de um filtro: cada data preenchida passa pelo ParseData (o erro vai no campo «de» ou
// «ate») e a recusada volta vazia, para não entrar na consulta (db.Condicoes.AddPeriodoDia não valida).
func PeriodoAceito(f apperr.Fields, de, ate string) (string, string) {
	if de != "" {
		if _, ok := ParseData(f, "de", de); !ok {
			de = ""
		}
	}
	if ate != "" {
		if _, ok := ParseData(f, "ate", ate); !ok {
			ate = ""
		}
	}
	return de, ate
}

// HojeData é Hoje() como time.Time à meia-noite em UTC (para somar dias e comparar com colunas date).
func HojeData() time.Time { return DiaEmBrasilia(time.Now()) }

// DiaCivil é o dia de calendário de t como ele vem (o ano, o mês e o dia do próprio valor), à meia-noite em UTC: o formato das
// colunas date. Não troca de fuso: para o dia de um instante no horário de Brasília, use DiaEmBrasilia.
func DiaCivil(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// DiaEmBrasilia é o dia de Brasília do instante t, à meia-noite em UTC (a baixa e o vencimento valem o dia do Brasil, não o do UTC).
func DiaEmBrasilia(t time.Time) time.Time { return DiaCivil(t.In(Fuso)) }

// DataISOOu lê AAAA-MM-DD; se o texto não for uma data válida, devolve o padrão.
func DataISOOu(s string, padrao time.Time) time.Time {
	if t, ok := DataISO(s); ok {
		return t
	}
	return padrao
}

// LayoutDataBR é o formato de tela e de mensagem: dd/mm/aaaa.
const LayoutDataBR = "02/01/2006"

// DataBR converte «2026-12-03» (ou um instante que começa assim, como «2026-12-03T10:00:00Z») em «03/12/2026».
// Texto que não começa com uma data válida volta como veio.
func DataBR(s string) string {
	if len(s) >= 10 {
		if t, err := DataISOComErro(s[:10]); err == nil {
			return t.Format(LayoutDataBR)
		}
	}
	return s
}

// DataBRDe formata t em dd/mm/aaaa no fuso que t já tem (não converte: quem precisa de Brasília chama t.In(br.Local()) antes
// ou usa DataBREm).
func DataBRDe(t time.Time) string { return t.Format(LayoutDataBR) }

// DataBREm formata t em dd/mm/aaaa no horário de Brasília.
func DataBREm(t time.Time) string { return t.In(Fuso).Format(LayoutDataBR) }

// LayoutDataHoraBR é o formato de tela e de mensagem com hora: dd/mm/aaaa hh:mm.
const LayoutDataHoraBR = "02/01/2006 15:04"

// DataHoraBRDe formata t em dd/mm/aaaa hh:mm no fuso que t já tem (não converte; veja DataBRDe).
func DataHoraBRDe(t time.Time) string { return t.Format(LayoutDataHoraBR) }

// DataHoraBREm formata t em dd/mm/aaaa hh:mm no horário de Brasília.
func DataHoraBREm(t time.Time) string { return t.In(Fuso).Format(LayoutDataHoraBR) }

// DataISOComErro preserva o erro de análise para quem o propaga ao chamador.
func DataISOComErro(s string) (time.Time, error) { return time.Parse(LayoutData, s) }
