package registro

import "strings"

// chaves é a lista do que um registro pode trazer. Chave fora dela sai como omitida (nunca se sabe o que há no valor) e o
// teste TestArquiteturaChavesDoRegistro reprova o código que a escreveu: chave nova entra aqui, depois de conferir que o
// valor não é dado pessoal nem segredo.
var chaves = conjunto(
	// formato único
	Tipo+" "+Area+" "+Acao+" "+Empresa+" "+Loja+" "+Usuario+" "+Agente+" "+Canal+" "+Aparelho+" "+Objeto+" "+
		Resultado+" "+DuracaoMS+" "+Operacao+" "+OperacaoOrigem+" "+Versao+" "+CodigoErro+"",
	// linha «http»
	"method path status ip request_id",
	// o que o código já registra
	`addr agendamento apagadas aprovacao aviso bloqueadas_cnpj_duplicado boleto bytes camada campanha chat chave cliente coluna com_erro
	consultadas consumidor conta contato convite copiados cstat definitivo destinatario detalhe dir documento documentos elegiveis empresa_id entrega env
	envio err erro esperando evento execucao exigido exportacao externo faixa falhas fallbacks ferramenta folga fonte grupo id idade ignorados iguais
	intervalo item job jornada key lancamento linha linhas link lista livre loja_id lote mensagem meses modelo motivo ms nota nsu numero numeros
	ocupadas oque origem pacote pagina panic parada particao passo pedido periodo pessoa projeto provedor reajuste recurso rede repo resumo rotina rotinas
	schema simulado stack tela tenant tentativa tentativas teto tokens uf user usuarios vinculo webhook`,
	// tarefas de fundo (REG-06A)
	`quantidade`,
)

func conjunto(grupos ...string) map[string]bool {
	out := map[string]bool{}
	for _, g := range grupos {
		for _, c := range strings.Fields(g) {
			out[c] = true
		}
	}
	return out
}

// Prevista diz se a chave está na lista (o «_detalhe» de uma prevista também está).
func Prevista(c string) bool { return chaves[c] || chaves[strings.TrimSuffix(c, "_detalhe")] }
