package plataforma

import (
	"strings"
	"time"
)

// ---------- Quando um alerta sai de novo (CD-18) ----------
// O dono pediu fim do «toda hora» (25/12/2026): o alerta aberto e igual sai na hora e depois com intervalos cada vez maiores
// (1 dia, 3 dias, 7 dias). Piorar ou voltar depois de resolvido sai na hora. Queda de verdade repete a cada 6 horas só no
// primeiro dia. Problema do Sentry sai uma vez só. Data de vencimento: no máximo um e-mail por dia e nada depois de 7 dias de
// vencida, fora um último aviso.

const (
	dia = 24 * time.Hour

	intervaloQueda       = 6 * time.Hour
	intervaloMinimoData  = dia
	prazoUltimoAvisoData = 7 * dia
)

// registroAlerta é a linha de plataforma_alertas.
type registroAlerta struct {
	nivel     string
	primeiro  time.Time // começo do episódio (volta a contar quando o alerta reabre ou piora)
	ultimo    time.Time
	resolvido bool
	regredido bool // o último envio foi por uma regressão do problema
}

// intervaloReenvio é quanto esperar para mandar de novo, pela idade do episódio no último envio.
func intervaloReenvio(queda bool, idade time.Duration) time.Duration {
	if queda {
		if idade < dia {
			return intervaloQueda
		}
		idade -= dia
	}
	switch {
	case idade < dia:
		return dia
	case idade < 4*dia:
		return 3 * dia
	}
	return 7 * dia
}

// queda diz se o alerta é de serviço fora do ar ou prestes a parar (os que insistem no primeiro dia).
func queda(a Alerta) bool {
	switch a.Titulo {
	case tituloErros5xx, tituloDiscoCheio, tituloBackupAtrasado, tituloSemBackup, tituloCopiaAtrasada:
		return true
	}
	return strings.HasPrefix(a.Titulo, tituloContainerParado)
}

func nivelPeso(n string) int {
	if n == "critico" {
		return 2
	}
	return 1
}

// deveEnviar decide pelo que já saiu. r = nil: nunca saiu.
func deveEnviar(a Alerta, r *registroAlerta, agora time.Time) bool {
	if r == nil || r.resolvido || nivelPeso(a.Nivel) > nivelPeso(r.nivel) {
		return true
	}
	if a.codigo != "" { // problema do Sentry: uma vez até ser resolvido; a regressão que não vimos resolver também conta
		return a.regrediu && !r.regredido
	}
	return agora.Sub(r.ultimo) >= intervaloReenvio(queda(a), r.ultimo.Sub(r.primeiro))
}

// dataDoAlerta acha a data informada pelo dono (VPS, domínio) de que o alerta fala.
func dataDoAlerta(a Alerta, vs []Vencimento) (Vencimento, bool) {
	if a.Area != "vps" {
		return Vencimento{}, false
	}
	for _, v := range vs {
		if v.Editavel && v.Vence != nil && strings.HasPrefix(a.Titulo, v.Titulo+" venc") {
			return v, true
		}
	}
	return Vencimento{}, false
}

// deveEnviarData aplica as regras das datas sobre tudo o que já saiu dessa data («vence em…» e «vencido» são a mesma).
// ultimoAviso marca o envio que encerra: passados 7 dias do vencimento.
func deveEnviarData(a Alerta, v Vencimento, vistos map[string]*registroAlerta, chave string, agora time.Time) (enviar, ultimoAviso bool) {
	var ultimo time.Time
	prefixo := "vps|" + v.Titulo + " venc"
	for k, r := range vistos {
		if strings.HasPrefix(k, prefixo) && r.ultimo.After(ultimo) {
			ultimo = r.ultimo
		}
	}
	if !ultimo.IsZero() && agora.Sub(ultimo) < intervaloMinimoData {
		return false, false
	}
	if fim := v.Vence.Add(prazoUltimoAvisoData); !agora.Before(fim) {
		return ultimo.Before(fim), true
	}
	return deveEnviar(a, vistos[chave], agora), false
}

// comoParar diz no e-mail o que faz o aviso parar.
func (s *Service) comoParar(a Alerta, data bool) string {
	endereco := ""
	if s.cfg.Host != "" {
		endereco = " (https://" + s.cfg.Host + "/#vps)"
	}
	switch {
	case data:
		return "corrija a data no console, em «VPS e serviços» › «Vencimentos» › «Informar datas»" + endereco + "."
	case a.codigo != "":
		return "marque o problema como resolvido no Sentry depois de corrigir. Este aviso é enviado uma única vez."
	case a.Titulo == tituloLeituraParada:
		return "confira NITROUS_SENTRY_API_TOKEN, _ORG, _PROJECT e _API_URL na VPS (docs/PRODUCAO.md, «Console do dono»)."
	case a.Titulo == tituloSemCopia || a.Titulo == tituloCopiaAtrasada:
		return "confira na VPS o envio do backup ao R2 (deploy/backup/relatar-falha.sh status; docs/PRODUCAO.md)."
	case strings.HasPrefix(a.Titulo, "TLS · "):
		return "renove o certificado desse endereço."
	}
	tela := map[string]string{"vps": "VPS e serviços", "banco": "Banco e backups", "erros": "Erros e desempenho", "fiscal": "Fiscal", "ia": "IA e mensagens", areaDoDominio: "Domínio e certificados"}[a.Area]
	if tela == "" {
		return "corrija a causa: o aviso é encerrado automaticamente quando ela deixar de ocorrer (veja no console)."
	}
	return "corrija a causa (console, «" + tela + "»): o aviso é encerrado automaticamente quando ela deixar de ocorrer."
}
