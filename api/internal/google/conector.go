package google

import (
	"nitrous/api/internal/integracoes/emailoauth"
)

// Provedor é o id do cartão na Central de integrações (e o provedor das conexões).
const Provedor = "google_agenda"

// Escopos pedidos. São os mínimos: nenhum lê agenda, e-mail, arquivos ou contatos da pessoa. O teste TestEscoposSaoMinimos trava a lista.
const (
	EscopoCalendario = "https://www.googleapis.com/auth/calendar.app.created" // só os calendários que o Nitrous criou
	EscopoLivreOcup  = "https://www.googleapis.com/auth/calendar.freebusy"    // só livre/ocupado, sem título nem detalhes
	EscopoPlanilhas  = "https://www.googleapis.com/auth/drive.file"           // só as planilhas que o Nitrous criou
)

var escopos = []string{EscopoCalendario, EscopoLivreOcup, EscopoPlanilhas, "openid", "email"}

// NovoConector cria o conector OAuth do Google Agenda e Planilhas, com o aplicativo do Nitrous no Google (o mesmo do Gmail, CON-09:
// client id e secret vêm do ambiente). Reaproveita a autorização, a troca de código e a renovação do pacote emailoauth.
func NovoConector(cfg emailoauth.Config) *emailoauth.Conector {
	return emailoauth.NovoGoogleAPI(cfg, emailoauth.EspecGoogle{
		ID: Provedor, Rota: "google-agenda", Nome: "Google",
		Escopos:   escopos,
		Exigidos:  []string{EscopoCalendario, EscopoLivreOcup, EscopoPlanilhas},
		MsgEscopo: "as permissões da Agenda e das Planilhas não foram todas concedidas; autorize novamente e mantenha todas marcadas",
	})
}

// Microsoft (Outlook), CRM-G14: o mesmo aplicativo do Azure do e-mail (CON-09), outro conector e outro escopo.
const (
	// ProvedorMicrosoft é o id do cartão «Outlook Agenda» na Central de integrações.
	ProvedorMicrosoft = "outlook_agenda"
	// EscopoGraphCalendario é o menor escopo delegado do Graph que cria o calendário «Nitrous», grava eventos nele e lê o calendário
	// principal. O Graph não tem escopo «só o que o app criou»; o app só chama o calendário dele e pede, do principal, só horário e
	// «ocupado/livre» ($select), nunca título, local, convidados ou corpo. O teste TestEscoposMicrosoftSaoMinimos trava a lista.
	EscopoGraphCalendario = "Calendars.ReadWrite"
)

var escoposMicrosoft = []string{EscopoGraphCalendario, "offline_access", "openid", "email"}

// NovoConectorMicrosoft cria o conector OAuth do Outlook Agenda com o aplicativo do Nitrous na Microsoft (o mesmo do e-mail Outlook:
// client id, secret e locatário vêm do ambiente). Reaproveita a autorização, a troca de código e a renovação do pacote emailoauth.
func NovoConectorMicrosoft(cfg emailoauth.Config) *emailoauth.Conector {
	return emailoauth.NovoMicrosoftAPI(cfg, emailoauth.EspecMicrosoft{
		ID: ProvedorMicrosoft, Rota: "outlook-agenda", Nome: "Outlook",
		Escopos:   escoposMicrosoft,
		Exigidos:  []string{EscopoGraphCalendario},
		MsgEscopo: "a permissão do calendário do Outlook não foi concedida; autorize novamente e mantenha-a marcada",
	})
}
