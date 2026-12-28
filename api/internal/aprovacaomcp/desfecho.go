package aprovacaomcp

// O que se diz de um pedido aprovado. Sino, e-mail, WhatsApp e celular (notificacoes) e a resposta do botão do Telegram usam Desfecho,
// para nenhum canal anunciar como feito o que falhou.

// msgErroInterno fica no lugar do erro que não é do produto (banco, rede, pânico): o erro de verdade só vai para o log.
const msgErroInterno = "Ocorreu um erro interno ao executar a ação. Confira o resultado antes de pedir novamente; se repetir, fale com o suporte."

const msgInterrompida = "A execução foi interrompida (o servidor reiniciou). Nada foi repetido: confira o resultado e solicite novamente, se precisar."

const tituloInterrompida = "Aprovado, mas a execução foi interrompida"

// desfechoNaTela é o rótulo que a tela mostra no lugar do de «falhou» quando não se sabe se a ação gravou; vazio nos outros casos.
func desfechoNaTela(estado, motivo string) string {
	if estado == "falhou" && motivo == msgInterrompida {
		return tituloInterrompida
	}
	return ""
}

// Desfecho devolve o título do resultado e, quando a ação falhou, o motivo que a tela mostra (erro_execucao). Na execução interrompida
// não se sabe se a ação chegou a gravar, então não se afirma que não executou.
func Desfecho(titulo string, falhou bool, motivo string) (cabeca, detalhe string) {
	switch {
	case !falhou:
		return "Aprovado e executado: " + titulo, ""
	case motivo == msgInterrompida:
		return tituloInterrompida + ": " + titulo, motivo
	}
	return "Aprovado, mas não executou: " + titulo, motivo
}

// DesfechoDoVoto é a resposta a quem aprovou um pedido de alçada: com outro voto ou nível esperando, ainda não está aprovado.
func DesfechoDoVoto(alvo, estado string) string {
	if estado == "pendente" {
		return "Seu voto foi registrado. Ainda falta outra aprovação: " + alvo + "."
	}
	return "Aprovado: " + alvo + "."
}
