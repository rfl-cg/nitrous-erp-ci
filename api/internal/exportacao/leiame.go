package exportacao

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
)

// descricaoReusada traz o significado das colunas dos CSV que vêm das exportações já existentes (cadastros, itens e o índice das notas):
// o cabeçalho delas é o das telas, e o dicionário só o descreve. O teste confere que nenhuma coluna ficou sem descrição.
var descricaoReusada = map[string]string{
	// cadastros
	"Código": "Código do cadastro.", "Tipo": "Tipo de pessoa: PF, PJ ou EX (exterior).", "Nome / fantasia": "Nome ou nome fantasia.", "Razão social": "Razão social.",
	"CPF/CNPJ": "CPF ou CNPJ.", "E-mail": "E-mail.", "Telefone": "Telefone.", "Celular": "Celular.", "Cidade": "Cidade.", "UF": "Estado (sigla).",
	"Vendedor": "Vendedor do cliente.", "Ativo": "Sim quando o cadastro está ativo.", "Cadastrado em": "Data do cadastro.",
	// itens
	"Código de barras": "Código de barras (EAN).", "Nome": "Nome do item.", "Grupo": "Grupo do item.", "Unidade": "Unidade de medida.", "Valor de custo": "Custo, em reais.",
	"Estoque": "Saldo total em estoque.", "Valor de venda": "Preço de venda, em reais.",
	// índice das notas
	"Loja": "Loja da nota.", "CNPJ da loja": "CNPJ da loja.", "Série": "Série da nota.", "Número": "Número da nota.", "Data": "Data de emissão (ou do evento).",
	"Situação": "Situação da nota.", "Chave de acesso": "Chave de acesso de 44 dígitos.", "Protocolo": "Protocolo de autorização.",
	"Destinatário, tomador ou fornecedor": "Quem recebeu, contratou ou vendeu.", "Valor": "Valor da nota, em reais.", "Arquivo no ZIP": "Caminho do XML dentro deste ZIP.",
}

// descricaoDe devolve o significado de uma coluna: o dicionário do arquivo, ou o das exportações reaproveitadas.
func descricaoDe(a arquivoGravado, titulo string) string {
	if d, ok := a.descCol[titulo]; ok {
		return d
	}
	if d, ok := descricaoReusada[titulo]; ok {
		return d
	}
	if strings.HasPrefix(titulo, "Vr. ") {
		return "Preço de venda do item na tabela de preço «" + strings.TrimPrefix(titulo, "Vr. ") + "», em reais."
	}
	return ""
}

// montarLeiame escreve o LEIAME.txt: o que é o pacote, como ler os arquivos e o dicionário de colunas de cada um.
func montarLeiame(empresa string, quando time.Time, arquivos []arquivoGravado) string {
	sort.SliceStable(arquivos, func(i, j int) bool { return arquivos[i].caminho < arquivos[j].caminho })
	var b strings.Builder
	fmt.Fprintf(&b, "DADOS DA EMPRESA — %s\nExportado em %s pelo Nitrous ERP.\n\n", empresa, br.DataHoraBRDe(quando.In(brt)))
	b.WriteString("Este ZIP contém os dados da sua empresa em formatos abertos, para armazenamento, conferência ou migração para outro sistema.\n\n")
	b.WriteString("COMO LER\n")
	b.WriteString("- Os arquivos .csv usam ponto e vírgula (;) como separador e UTF-8 com marca de ordem (o Excel e o LibreOffice abrem com os acentos certos).\n")
	b.WriteString("- Valores em reais e quantidades usam vírgula como separador decimal (12,50). Datas são exportadas como dd/mm/aaaa;  data e hora, no horário de Brasília.\n")
	b.WriteString("- Os identificadores (coluna ID) relacionam os arquivos entre si:  o «ID do pedido» dos itens é o «ID» de vendas/pedidos.csv, e assim por diante.\n")
	b.WriteString("- A pasta dados-brutos/ contém CADA tabela de dados da empresa como está no banco (um arquivo por tabela, só as que têm registros): identificadores UUID, datas no formato AAAA-MM-DD, números com ponto decimal e campos vazios para «sem valor». Fotos, assinaturas e outros conteúdos binários são exportados como arquivos em dados-brutos/arquivos/<tabela>/ (a coluna do CSV informa o caminho). Registros excluídos não são incluídos. O arquivo dados-brutos/indice-tabelas.csv lista todas as tabelas e dados-brutos/colunas-omitidas.csv, as colunas não exportadas.\n")
	b.WriteString("- Células que começariam com = + - @ levam uma aspa simples na frente, para a planilha não as tratar como fórmula. Remova a aspa antes de reimportar.\n\n")
	b.WriteString("CONTEÚDO NÃO INCLUÍDO\n")
	b.WriteString("- Senhas, chaves de API, certificados digitais, tokens e qualquer credencial: nunca são exportados.\n")
	b.WriteString("- Registros excluídos e notas fiscais de homologação, simuladas ou em rascunho.\n")
	b.WriteString("- Sessões, códigos de verificação, caches e filas técnicas (a lista, com o motivo de cada uma, está em dados-brutos/indice-tabelas.csv). O histórico de auditoria é exportado em dados-brutos/audit_log.csv.\n\n")
	b.WriteString("ARQUIVOS E COLUNAS\n")
	for _, a := range arquivos {
		fmt.Fprintf(&b, "\n%s — %d linha(s)\n  %s\n", a.caminho, a.linhas, a.desc)
		for _, c := range a.colunas {
			d := descricaoDe(a, c)
			if d == "" {
				d = "(sem descrição)" // o teste confere que isto nunca acontece
			}
			fmt.Fprintf(&b, "  - %s: %s\n", c, d)
		}
	}
	b.WriteString("\nOs XML das notas ficam em notas/ (uma pasta por tipo de nota) e os anexos em anexos/. Confira a integridade do ZIP pela impressão SHA-256 mostrada no sistema.\n")
	return b.String()
}
