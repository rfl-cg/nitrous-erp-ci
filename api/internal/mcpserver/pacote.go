package mcpserver

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
)

type ContarPacoteIn struct {
	Mes     string   `json:"mes" jsonschema:"mês do pacote, AAAA-MM"`
	LojaIDs []string `json:"loja_ids,omitempty" maxItems:"200" jsonschema:"lojas do pacote; vazio: todas a que a chave acessa"`
}

type GerarPacoteIn struct {
	Mes          string   `json:"mes" jsonschema:"mês do pacote, AAAA-MM (data de emissão; data de entrada nas recebidas)"`
	LojaIDs      []string `json:"loja_ids,omitempty" maxItems:"200" jsonschema:"lojas do pacote; vazio: todas a que a chave acessa"`
	EnviarPara   string   `json:"enviar_para,omitempty" jsonschema:"e-mail do contador: com ele, o ZIP é enviado assim que ficar pronto (anexo, ou link com validade (padrão 90 dias) acima de 20 MB)"`
	SemNFe       bool     `json:"sem_nfe,omitempty" jsonschema:"deixa as NF-e emitidas fora"`
	SemNFCe      bool     `json:"sem_nfce,omitempty" jsonschema:"deixa as NFC-e emitidas fora"`
	SemNFSe      bool     `json:"sem_nfse,omitempty" jsonschema:"deixa as NFS-e emitidas fora"`
	SemRecebidas bool     `json:"sem_recebidas,omitempty" jsonschema:"deixa as NF-e recebidas fora"`
}

type EnviarPacoteIn struct {
	ID   string `json:"id" jsonschema:"id (uuid) do pacote pronto (veja listar_pacotes_contador)"`
	Para string `json:"para" jsonschema:"e-mail do contador"`
}

type VerPacoteIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do pacote (veja listar_pacotes_contador)"`
}

type ReenviarPacoteIn struct {
	ID string `json:"id" jsonschema:"id (uuid) do pacote já enviado, que tem e-mail de destino (veja ver_pacote_contador)"`
}

type PacotesOut struct {
	Pacotes []pacote.Pacote `json:"pacotes"`
}

// idPacote lê o id do pacote com o texto de erro próprio do pacote («id: identificador inválido.»).
func idPacote(s string) (uuid.UUID, error) {
	//uid:ok texto próprio: «<campo>: identificador inválido.»
	id, err := uuid.Parse(s)
	if err != nil {
		return id, apperr.InvalidMsg("id: identificador inválido.")
	}
	return id, nil
}

func idsDeTexto(ids []string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, s := range ids {
		//uid:ok texto próprio: «<campo>: identificador inválido.»
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, apperr.InvalidMsg("loja_ids: identificador inválido.")
		}
		out = append(out, id)
	}
	return out, nil
}

func addPacote(b *builder, d Deps) {
	b.em(acesso.IAFiscal)
	ro := &mcp.ToolAnnotations{ReadOnlyHint: true}
	def(b, &mcp.Tool{Name: "contar_pacote_contador", Description: "Conta o que entra no pacote do contador de um mês (XML de NF-e, NFC-e e NFS-e emitidas, NF-e recebidas e eventos) e informa quantas notas não serão incluídas (em digitação, de homologação). Somente leitura, sem efeito.", Annotations: ro},
		func(ctx context.Context, in ContarPacoteIn) (pacote.Contagem, error) {
			ids, err := idsDeTexto(in.LojaIDs)
			if err != nil {
				return pacote.Contagem{}, err
			}
			return d.Pacote.Contar(ctx, in.Mes, ids, nil)
		})
	def(b, &mcp.Tool{Name: "listar_pacotes_contador", Description: "Lista o histórico dos pacotes do contador (12 meses): mês, lojas, forma de entrega (baixado, e-mail, automático), situação, progresso e resultado do envio. Somente leitura.", Annotations: ro},
		func(ctx context.Context, _ struct{}) (PacotesOut, error) {
			l, err := d.Pacote.Listar(ctx)
			return PacotesOut{Pacotes: l}, err
		})
	def(b, &mcp.Tool{Name: "gerar_pacote_contador", Description: "Gera o pacote do contador (ZIP com os XML das notas do mês, os eventos e o resumo em PDF e CSV) em segundo plano e devolve o pacote com a situação «gerando»; acompanhe por listar_pacotes_contador. Para enviar ao contador, use enviar_pacote_contador depois que ele ficar pronto. Requer escopo mcp:write.", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false)}},
		func(ctx context.Context, in GerarPacoteIn) (pacote.Pacote, error) {
			ids, err := idsDeTexto(in.LojaIDs)
			if err != nil {
				return pacote.Pacote{}, err
			}
			c := pacote.Tudo()
			c.NFe, c.NFCe, c.NFSe, c.Recebidas = !in.SemNFe, !in.SemNFCe, !in.SemNFSe, !in.SemRecebidas
			return d.Pacote.Gerar(ctx, pacote.EntradaPacote{Mes: in.Mes, LojaIDs: ids, Conteudo: &c})
		})
	def(b, &mcp.Tool{Name: "enviar_pacote_contador", Description: "Envia por e-mail ao contador um pacote que já está pronto (anexo, ou link com validade (padrão 90 dias) acima de 20 MB). Há envio de e-mail externo: confirme o endereço com o usuário. Requer escopo mcp:write. Sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in EnviarPacoteIn) (pacote.Pacote, error) {
			id, err := idPacote(in.ID)
			if err != nil {
				return pacote.Pacote{}, err
			}
			return d.Pacote.Enviar(ctx, id, pacote.EntradaEnvio{Para: in.Para})
		})
	def(b, &mcp.Tool{Name: "ver_pacote_contador", Description: "Devolve um pacote do histórico do contador: mês, lojas, situação (gerando, pronto, baixado, enviado, falhou), progresso, quantidade de XML e eventos, nome e tamanho do ZIP, se ele ainda está armazenado e o resultado do envio por e-mail. O arquivo não é disponibilizado pelo MCP. Exige fiscal.pacote_contador.ver. Somente leitura.", Annotations: ro},
		func(ctx context.Context, in VerPacoteIn) (pacote.Pacote, error) {
			id, err := idPacote(in.ID)
			if err != nil {
				return pacote.Pacote{}, err
			}
			return d.Pacote.Obter(ctx, id)
		})
	def(b, &mcp.Tool{Name: "reenviar_pacote_contador", Description: "Reenvia por e-mail, ao mesmo endereço anterior, um pacote que falhou no envio ou que o contador não recebeu (anexo, ou link com validade (padrão 90 dias) acima de 20 MB). Há envio real de e-mail externo: confirme com o usuário antes de chamar. Um pacote sem e-mail de destino recusa (use enviar_pacote_contador). Exige fiscal.pacote_contador e fiscal.pacote_contador.ver (a chave com mcp:write e mcp:read, de um usuário que tem as duas); o pedido sempre exige aprovação de uma pessoa, mesmo com a classe em «liberar».", Annotations: &mcp.ToolAnnotations{DestructiveHint: num.Ptr(false), OpenWorldHint: num.Ptr(true)}},
		func(ctx context.Context, in ReenviarPacoteIn) (pacote.Pacote, error) {
			id, err := idPacote(in.ID)
			if err != nil {
				return pacote.Pacote{}, err
			}
			return d.Pacote.Reenviar(ctx, id)
		})
}
