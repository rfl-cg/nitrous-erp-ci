package canais

import "nitrous/api/internal/platform/apperr"

// erroDaConta é a recusa de toda ação sobre uma conta de canal cuja situação não deixa agir (DUP-205): conta desconectada
// («A conta está desconectada.») ou a precisar de reconexão («A conta precisa ser reconectada antes de <antes>.»); ambas 409.
// `antes` é a ação no infinitivo («importar», «publicar»). Com `antes` vazio só a desconexão recusa: quem só precisa da conta
// ligada ao canal (contaDoAnuncio, repasses) deixa a conta em «reconectar» passar, como sempre. Devolve nil quando a situação
// deixa agir. É o único lugar que escreve esses textos; a guarda de arqtest reprova a cópia.
func erroDaConta(situacao, antes string) error {
	switch situacao {
	case SituacaoDesconectada:
		return apperr.Conflict("A conta está desconectada.")
	case SituacaoReconectar:
		if antes != "" {
			return apperr.Conflict("A conta precisa ser reconectada antes de " + antes + ".")
		}
	}
	return nil
}
