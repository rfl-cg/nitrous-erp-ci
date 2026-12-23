package contabilidade

import (
	"slices"
	"strings"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// participantes é o cadastro do bloco 0 (0150) que a coleta monta: código → participante. Serve ao EFD ICMS/IPI (coleta.go)
// e ao EFD Contribuições (contrib.go); o que difere entre os dois é só o contexto de quem chama (DUP-233).
type participantes map[string]sped.Participante

// add grava o primeiro participante de cada código; código vazio é ignorado.
func (ps participantes) add(p sped.Participante) {
	if p.Cod == "" {
		return
	}
	if _, ok := ps[p.Cod]; !ok {
		ps[p.Cod] = p
	}
}

// lista devolve os participantes ordenados por código (o bloco 0 também ordena; a ordem fixa só evita o sorteio do mapa).
func (ps participantes) lista() []sped.Participante {
	out := make([]sped.Participante, 0, len(ps))
	for _, p := range ps {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b sped.Participante) int { return strings.Compare(a.Cod, b.Cod) })
	return out
}

// deDestinatario monta o participante a partir do destinatário (ou tomador) da nota e devolve também o código (CNPJ ou CPF).
func deDestinatario(d destJSON) (sped.Participante, string) {
	cnpj, cpf := docParticipante(d.Documento)
	cod := texto.PrimeiroSemAparar(cnpj, cpf)
	return sped.Participante{Cod: cod, Nome: d.Nome, CNPJ: cnpj, CPF: cpf, IE: br.Digits(d.IE), CodMun: br.Digits(d.CodigoMunicipio), Suframa: d.Suframa,
		End: d.Logradouro, Num: d.Numero, Compl: d.Complemento, Bairro: d.Bairro}, cod
}

// deEmitente monta o participante a partir do emitente de uma NF-e recebida. O documento é o CNPJ ou o CPF do XML e, na falta,
// docPadrao (o do cadastro da compra); o nome é o do XML e, na falta, nomePadrao. Emitente vazio (sem XML) usa só os padrões.
func deEmitente(em nfexml.Emit, docPadrao, nomePadrao string) sped.Participante {
	cnpj, cpf := docParticipante(texto.PrimeiroSemAparar(em.CNPJ, em.CPF, docPadrao))
	return sped.Participante{Cod: texto.PrimeiroSemAparar(cnpj, cpf), Nome: texto.PrimeiroSemAparar(em.XNome, nomePadrao), CNPJ: cnpj, CPF: cpf,
		IE: br.Digits(em.IE), CodMun: br.Digits(em.End.CMun), End: em.End.Lgr, Num: em.End.Nro, Compl: em.End.Cpl, Bairro: em.End.Bairro}
}
