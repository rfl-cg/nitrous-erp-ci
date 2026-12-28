package notas

import (
	"context"
	"fmt"
	"hash/crc32"
	"regexp"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// Uma nota fictícia por CNPJ, entregue primeiro como resumo. Ciência libera o XML.
// O estado das ciências pertence ao service (sem dados compartilhados entre apps/testes); cada chamada monta um
// destinatarioSimulado com o emissor da loja e esse estado.
type cienciasSimuladas struct {
	mu sync.Mutex
	m  map[string]bool
	// divergentes: chave → resposta da consulta das notas que o simulador diz já ter autorizado com outra chave (gatilho SIMULAR CHAVE DIVERGENTE);
	// procs: chave → o nfeProc (sem assinatura) que a distribuição por chave entrega.
	divergentes map[string]fiscal.Retorno
	procs       map[string][]byte
}

func novasCiencias() *cienciasSimuladas {
	return &cienciasSimuladas{m: map[string]bool{}, divergentes: map[string]fiscal.Retorno{}, procs: map[string][]byte{}}
}

var reProtNFe = regexp.MustCompile(`(?s)<protNFe.*?</protNFe>`)

type destinatarioSimulado struct {
	emissorSimulado
	estado *cienciasSimuladas
}

// Autorizar: com SIMULAR CHAVE DIVERGENTE no nome do destinatário, a SEFAZ simulada responde 539 (duplicidade com diferença na chave)
// apontando a chave que ela já tem para esta numeração (outro cNF), e passa a confirmar essa chave na consulta.
func (e *destinatarioSimulado) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	if d := n.Destinatario; d != nil && strings.Contains(strings.ToUpper(d.Nome), "SIMULAR CHAVE DIVERGENTE") {
		if err := ctx.Err(); err != nil {
			return fiscal.Retorno{}, err
		}
		outra := n
		outra.CodigoNumerico = "99999999"
		if n.CodigoNumerico == outra.CodigoNumerico {
			outra.CodigoNumerico = "99999998"
		}
		// OUTRO DADO: a outra chave tem uma operação diferente (o Adotar tem de recusar e mostrar a diferença).
		if strings.Contains(strings.ToUpper(d.Nome), "OUTRO DADO") {
			outra.NaturezaOperacao = "Outra operação (simulada)"
		}
		autorizada, err := e.emissorSimulado.Autorizar(ctx, outra)
		if err != nil || autorizada.Chave == "" {
			return fiscal.Retorno{}, fmt.Errorf("não foi possível simular a outra chave: %v", err)
		}
		chave := autorizada.Chave
		consulta := fiscal.Retorno{CStat: 100, XMotivo: textoSimulacao, Chave: chave, Protocolo: autorizada.Protocolo, Simulado: true}
		if m := reProtNFe.Find(autorizada.XMLAutorizado); m != nil {
			consulta.XMLResposta = []byte(`<retConsSitNFe xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00">` + string(m) + `</retConsSitNFe>`)
		}
		e.estado.mu.Lock()
		e.estado.divergentes[chave] = consulta
		e.estado.procs[chave] = autorizada.XMLAutorizado
		e.estado.mu.Unlock()
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso [chNFe:" + chave + "] (simulada)", Simulado: true}, nil
	}
	return e.emissorSimulado.Autorizar(ctx, n)
}

// BaixarXMLPorChave: a distribuição por chave entrega o nfeProc da outra chave simulada (sem assinatura: o simulador não assina).
func (e *destinatarioSimulado) BaixarXMLPorChave(ctx context.Context, cnpj, chave string) (fiscal.Distribuicao, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.Distribuicao{}, err
	}
	e.estado.mu.Lock()
	proc, ok := e.estado.procs[chave]
	e.estado.mu.Unlock()
	if !ok {
		return fiscal.Distribuicao{CStat: 137, Motivo: textoSimulacao + ": nenhum documento localizado"}, nil
	}
	return fiscal.Distribuicao{CStat: 138, Motivo: textoSimulacao, Documentos: []fiscal.DocumentoDFe{{NSU: "000000000000001", Schema: "procNFe_v4.00.xsd", XML: proc}}}, nil
}

func (e *destinatarioSimulado) Consultar(ctx context.Context, chave string) (fiscal.Retorno, error) {
	e.estado.mu.Lock()
	retorno, ok := e.estado.divergentes[chave]
	e.estado.mu.Unlock()
	if ok {
		return retorno, ctx.Err()
	}
	return e.emissorSimulado.Consultar(ctx, chave)
}

func (e *destinatarioSimulado) Manifestar(ctx context.Context, v fiscal.Evento, tipo string) (fiscal.Retorno, error) {
	r, err := e.Simulado.Manifestar(ctx, v, tipo)
	if err == nil && (tipo == "210210" || tipo == "210200") {
		e.estado.mu.Lock()
		e.estado.m[v.CNPJ] = true
		e.estado.mu.Unlock()
	}
	return r, err
}
func (e *destinatarioSimulado) Distribuir(ctx context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
	if err := ctx.Err(); err != nil {
		return fiscal.Distribuicao{}, err
	}
	agora := time.Now().In(brt)
	numero := int(crc32.ChecksumIEEE([]byte(cnpj))%900000) + 1
	chave, _, err := sefaz.GerarChave(fiscal.Nota{UF: "BA", Modelo: 55, Serie: 1, Numero: numero, Ambiente: fiscal.Homologacao, Emissao: agora, TipoEmissao: 1, CodigoNumerico: "12345678", Emitente: fiscal.Emitente{CNPJ: "22333444000181"}})
	if err != nil {
		return fiscal.Distribuicao{}, err
	}
	e.estado.mu.Lock()
	ciente := e.estado.m[cnpj]
	e.estado.mu.Unlock()
	r := fiscal.Distribuicao{CStat: 137, Motivo: textoSimulacao, UltNSU: nsu, MaxNSU: nsu}
	if nsu == "000000000000000" {
		r.CStat = 138
		r.UltNSU = "000000000000001"
		r.MaxNSU = "000000000000002"
		r.Documentos = []fiscal.DocumentoDFe{{NSU: r.UltNSU, Schema: "resNFe_v1.01.xsd", XML: []byte(fmt.Sprintf(`<resNFe xmlns="http://www.portalfiscal.inf.br/nfe"><chNFe>%s</chNFe><CNPJ>22333444000181</CNPJ><xNome>FORNECEDOR SIMULADO SEM VALOR FISCAL</xNome><dhEmi>%s</dhEmi><vNF>20.00</vNF></resNFe>`, chave, agora.Format(time.RFC3339)))}}
	} else if nsu == "000000000000001" && ciente {
		r.CStat = 138
		r.UltNSU = "000000000000002"
		r.MaxNSU = r.UltNSU
		r.Documentos = []fiscal.DocumentoDFe{{NSU: r.UltNSU, Schema: "procNFe_v4.00.xsd", XML: []byte(fmt.Sprintf(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe"><NFe><infNFe Id="NFe%s"><ide><mod>55</mod><serie>1</serie><nNF>%d</nNF><dhEmi>%s</dhEmi><tpAmb>2</tpAmb></ide><emit><CNPJ>22333444000181</CNPJ><xNome>FORNECEDOR SIMULADO SEM VALOR FISCAL</xNome></emit><dest><CNPJ>%s</CNPJ></dest><det><prod><cProd>SIM1</cProd><xProd>PRODUTO SIMULADO</xProd><NCM>61091000</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>2</qCom><vUnCom>10</vUnCom><vProd>20</vProd></prod></det><total><ICMSTot><vNF>20.00</vNF></ICMSTot></total></infNFe></NFe><protNFe><infProt><nProt>SIMULADO-0000001</nProt><cStat>100</cStat></infProt></protNFe></nfeProc>`, chave, numero, agora.Format(time.RFC3339), cnpj))}}
	}
	return r, nil
}
