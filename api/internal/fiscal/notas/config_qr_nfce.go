package notas

import (
	"strconv"

	"nitrous/api/internal/platform/apperr"
)

func (c FiscalConfigNFCe) versaoQR(ambiente, trava int) int {
	return c.versaoQRPadrao(ambiente, trava, 2)
}

// versaoQRPadrao: a trava global vence, depois a escolha da loja no ambiente e por fim o padrão da UF (regrasPorUF).
// Bahia: 2 até a homologação da SEFAZ-BA confirmar a NT 2025.001 (QR Code 3.x). Para trocar a UF inteira, mude QRVersaoPadrao
// em uf_regras.go; para trocar uma loja, use a versão do QR Code na configuração fiscal da loja.
func (c FiscalConfigNFCe) versaoQRPadrao(ambiente, trava, padrao int) int {
	if trava == 2 || trava == 3 {
		return trava
	}
	versao := c.QRVersaoHomologacao
	if ambiente == 1 {
		versao = c.QRVersaoProducao
	}
	if versao != nil {
		return *versao
	}
	return padrao
}

// versaoQRDaLoja aplica o padrão da UF da loja.
func (c FiscalConfig) versaoQRDaLoja(ambiente, trava int) int {
	return c.NFCe.versaoQRPadrao(ambiente, trava, regrasDaUF(c.UF).QRVersaoPadrao)
}

func nomeAmbienteNFCe(ambiente int) string {
	if ambiente == 1 {
		return "Produção"
	}
	return "Homologação"
}

func validarCSCAoSalvar(antes FiscalConfig, nfce FiscalConfigNFCe, trava int, credenciais map[int]credencialCSC) error {
	f := apperr.Fields{}
	for ambiente, cred := range credenciais {
		if cred.limpar && cred.csc == "" && (nfce.versaoQR(ambiente, trava) == 2 || nfce.versaoQR(ambiente, 0) == 2) {
			nome := nomeAmbienteNFCe(ambiente)
			f.Add(cred.campoCSC, "O QR Code de "+nome+" usa o CSC na versão 2. Mude a "+nome+" para a versão 3 antes de excluir.")
		}
	}
	ambiente := nfce.Ambiente
	if err := f.Err(); err != nil || nfce.versaoQR(ambiente, trava) != 2 {
		return err
	}
	cred := credenciais[ambiente]
	if cred.csc == "" && !antes.temCSC(ambiente) {
		// Configurações legadas sem CSC podem continuar incompletas no mesmo ambiente e versão.
		if antes.NFCe.Ambiente == ambiente && antes.NFCe.versaoQR(ambiente, trava) == 2 {
			return nil
		}
		return apperr.Invalid(map[string]string{cred.campoCSC: "A versão 2 do QR Code usa o CSC. Informe o CSC antes de alterar a versão."})
	}
	token := antes.NFCe.tokenCSC(ambiente)
	if cred.token != nil {
		token = *cred.token
	}
	id, err := strconv.Atoi(token)
	if err != nil || id < 1 || id > 999999 {
		return apperr.Invalid(map[string]string{cred.campoCSC: "A versão 2 do QR Code usa o ID do token e o CSC. Informe um ID do token válido."})
	}
	return nil
}
