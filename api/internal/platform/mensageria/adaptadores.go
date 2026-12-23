package mensageria

import "context"

// Esqueletos dos provedores reais. NÃO enviam nada: existem para fixar o nome gravado no canal e o ponto de encaixe.
//
// Como implementar (tarefas CH):
//   - WhatsApp (CH, whatsmeow): implemente Provedor com Nome() = ProvedorWhatsmeow e Tipos() = [CanalWhatsApp]. A sessão
//     (pareamento por QR, chaves) fica no armazenamento da empresa, cifrada pelo cofre; Conta.Credenciais leva só a
//     referência da sessão. Mapeie os recibos do WhatsApp para Service.RegistrarStatus(idExterno, Status).
//     Respostas de «SAIR»/«PARAR» chamam Service.RegistrarRespostaEntrante (revoga o consentimento).
//   - Telegram (CON-11): implementado em internal/telegram (adaptador.go), registrado na montagem da aplicação.
//   - Registre o adaptador com Service.RegistrarProvedor na montagem da aplicação (internal/app/app.go) e troque
//     Disponivel() para true. Enquanto Disponivel() for false o canal não liga (a tela mostra «em breve»).
//   - Erros definitivos (contato sem WhatsApp, bot bloqueado): devolva Permanente(err).

// WhatsmeowEsqueleto é o lugar do adaptador do WhatsApp não oficial (whatsmeow).
type WhatsmeowEsqueleto struct{}

func (WhatsmeowEsqueleto) Nome() string     { return ProvedorWhatsmeow }
func (WhatsmeowEsqueleto) Tipos() []string  { return []string{CanalWhatsApp} }
func (WhatsmeowEsqueleto) Disponivel() bool { return false }
func (WhatsmeowEsqueleto) Enviar(context.Context, Conta, Mensagem) (Resultado, error) {
	return Resultado{}, Permanente(ErrNaoImplementado)
}
