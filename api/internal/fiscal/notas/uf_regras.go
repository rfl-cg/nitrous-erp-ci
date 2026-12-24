package notas

import (
	"nitrous/api/internal/platform/br"
	"time"
)

// RegrasUF reúne as regras que variam por UF do emitente. Só a UF listada tem a regra; as demais seguem o padrão nacional.
// Para regra nova de outra UF, acrescente a entrada aqui (e o arquivo de dados, se houver); o código não testa "BA" fora deste mapa.
type RegrasUF struct {
	// ContingenciaProximoDiaUtil: a NFC-e em contingência offline precisa ser autorizada até o 1º dia útil seguinte (RICMS-BA, art. 107-G, II).
	ContingenciaProximoDiaUtil bool
	// ContingenciaViasDanfe: número de vias do DANFE NFC-e impresso em contingência, sempre completo (RICMS-BA, art. 107-G, I).
	ContingenciaViasDanfe int
	// NFCeDocumentoAPartirDe: a NFC-e a partir deste total exige CPF/CNPJ do destinatário (RICMS-BA, art. 107-D, § 2º, II). Vazio = não exige.
	NFCeDocumentoAPartirDe string
	// SemInutilizacaoDesde: a UF não aceita mais a inutilização de numeração a partir desta data
	// (Ajuste SINIEF 38/2026 e 40/2026, com efeitos de 11/11/2026 para AC, BA e SP).
	SemInutilizacaoDesde string
	// JanelasCancelamento: prazos de cancelamento (RICMS-BA, art. 92 e 107-H) ficam em prazosCancelamentoPorUF; aqui, o prazo da nota de regularização.
	RegularizacaoDias int
	// QRVersaoPadrao: versão do QR Code da NFC-e usada quando a loja não escolheu (2 = NT 2015.002; 3 = NT 2025.001).
	QRVersaoPadrao int
	// FECEP: a UF tem tabela de FECEP por NCM (fecep_<uf>.json).
	FECEP bool
}

var regrasPorUF = map[string]RegrasUF{
	"BA": {
		ContingenciaProximoDiaUtil: true,
		ContingenciaViasDanfe:      2,
		NFCeDocumentoAPartirDe:     "500.00",
		SemInutilizacaoDesde:       "2026-11-11",
		RegularizacaoDias:          60,
		QRVersaoPadrao:             2, // sobe para 3 quando a homologação da SEFAZ-BA confirmar a NT 2025.001
		FECEP:                      true,
	},
}

func regrasDaUF(uf string) RegrasUF {
	r := regrasPorUF[uf]
	if r.QRVersaoPadrao == 0 {
		r.QRVersaoPadrao = 2
	}
	return r
}

// inutilizacaoEncerrada diz se a UF já não aceita inutilizar numeração em data.
func inutilizacaoEncerrada(uf string, data time.Time) bool {
	desde := regrasDaUF(uf).SemInutilizacaoDesde
	if desde == "" {
		return false
	}
	t, ok := br.DataISOEm(desde, data.Location())
	return ok && !data.Before(t)
}

// regularizacaoDiasDaChave devolve o prazo de regularização da UF que autorizou a nota (a UF está na chave), ou 0.
func regularizacaoDiasDaChave(chave string) int {
	if len(chave) != 44 {
		return 0
	}
	for uf, r := range regrasPorUF {
		if r.RegularizacaoDias > 0 && br.CodigoUF(uf) == chave[:2] {
			return r.RegularizacaoDias
		}
	}
	return 0
}
