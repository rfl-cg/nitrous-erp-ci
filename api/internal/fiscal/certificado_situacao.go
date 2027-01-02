package fiscal

import "time"

// JanelaCertificadoVencendo é quantos dias antes do vencimento o certificado A1 passa a «vencendo».
const JanelaCertificadoVencendo = 30

// SituacaoDoCertificado é a única conta de validade do certificado A1 (ROB-112), usada pela
// configuração fiscal e pela do NFS-e, e também pelo certificado da API de banco (DUP-267). O relógio vem por parâmetro para poder ser fixado no teste.
//
//   - «vencido»: o instante de validade já chegou (agora >= ate), mesmo que faltem só segundos.
//     Os dias vêm negativos (venceu há tantos dias inteiros; 0 se venceu há menos de um dia).
//   - «vencendo»: faltam até 30 dias; os dias contam para cima (23 h faltando = 1 dia).
//   - «valido»: faltam mais de 30 dias.
func SituacaoDoCertificado(ate, agora time.Time) (situacao string, dias int) {
	if !agora.Before(ate) {
		return "vencido", -int(agora.Sub(ate) / (24 * time.Hour))
	}
	falta := ate.Sub(agora)
	dias = int(falta / (24 * time.Hour))
	if falta%(24*time.Hour) != 0 {
		dias++
	}
	if dias <= JanelaCertificadoVencendo {
		return "vencendo", dias
	}
	return "valido", dias
}
