package notas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/fiscal/sefaz"
)

// mdfeSimulado é o emissor do MDF-e em modo simulado (ConfigEmissao.Simulado), como o emissorSimulado da NF-e: nada vai à SEFAZ,
// o manifesto sai «autorizado» com protocolo de mentira e marcado como sem valor fiscal. Serve a demonstração e ao E2E.
// A razão social com «SIMULAR REJEICAO MDFE» faz a autorização ser rejeitada (cStat 539), para testar a tela; com
// «SIMULAR MDFE NAO CONSTA», a consulta responde cStat 217 (o manifesto não consta na base da SEFAZ).
type mdfeSimulado struct{ rejeitar, naoConsta bool }

func protocoloSimuladoMDFe(chave string) string { return "999" + chave[22:34] }

func (e mdfeSimulado) AutorizarMDFe(ctx context.Context, xml []byte, chave string) (sefaz.RetornoMDFe, error) {
	if err := ctx.Err(); err != nil {
		return sefaz.RetornoMDFe{}, err
	}
	if e.rejeitar {
		return sefaz.RetornoMDFe{CStat: 539, XMotivo: "Rejeição simulada: duplicidade de MDF-e (simulada)", Chave: chave}, nil
	}
	prot := protocoloSimuladoMDFe(chave)
	agora := time.Now().Format(time.RFC3339)
	corpo := strings.TrimSpace(strings.TrimPrefix(string(xml), `<?xml version="1.0" encoding="UTF-8"?>`))
	proc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><mdfeProc xmlns="http://www.portalfiscal.inf.br/mdfe" versao="3.00">%s<protMDFe versao="3.00"><infProt><tpAmb>2</tpAmb><verAplic>SIMULADO</verAplic><chMDFe>%s</chMDFe><dhRecbto>%s</dhRecbto><nProt>%s</nProt><cStat>100</cStat><xMotivo>%s</xMotivo></infProt></protMDFe></mdfeProc>`,
		corpo, chave, agora, prot, textoSimulacao)
	return sefaz.RetornoMDFe{CStat: 100, XMotivo: textoSimulacao, Chave: chave, Protocolo: prot, Autorizado: time.Now(), XMLProc: []byte(proc)}, nil
}

func (e mdfeSimulado) ConsultarMDFe(ctx context.Context, chave string) (sefaz.RetornoMDFe, error) {
	if err := ctx.Err(); err != nil {
		return sefaz.RetornoMDFe{}, err
	}
	if e.naoConsta {
		return sefaz.RetornoMDFe{CStat: sefaz.CStatMDFeNaoConsta, XMotivo: "Rejeição simulada: MDF-e não consta na base de dados da SEFAZ", Chave: chave}, nil
	}
	return sefaz.RetornoMDFe{CStat: 100, XMotivo: textoSimulacao, Chave: chave, Protocolo: protocoloSimuladoMDFe(chave), Autorizado: time.Now()}, nil
}

func (e mdfeSimulado) EventoMDFe(ctx context.Context, v sefaz.EventoMDFe) (sefaz.RetornoMDFe, error) {
	if err := ctx.Err(); err != nil {
		return sefaz.RetornoMDFe{}, err
	}
	prot := fmt.Sprintf("998%012d", time.Now().UnixNano()%1000000000000)
	return sefaz.RetornoMDFe{CStat: sefaz.CStatMDFeEventoOK, XMotivo: textoSimulacao, Chave: v.Chave, Protocolo: prot}, nil
}

// NaoEncerradosMDFe: no simulado a SEFAZ não existe; a lista vem vazia (o aviso diz que nada foi consultado).
func (e mdfeSimulado) NaoEncerradosMDFe(ctx context.Context, cnpj string) (sefaz.RetornoMDFe, []string, error) {
	return sefaz.RetornoMDFe{CStat: 112, XMotivo: textoSimulacao}, nil, ctx.Err()
}

func (mdfeSimulado) Close() {}
