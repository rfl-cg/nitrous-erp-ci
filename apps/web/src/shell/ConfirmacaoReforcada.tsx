import { concluirConfirmacao, filaConfirmacao } from "../lib/confirmacao-reforcada";
import { api } from "../lib/session";
import { useArmazem } from "../lib/store-externo";
import { type CorpoReconfirmar, type MetodoConfirmacao, ReconfirmarIdentidade } from "../ui/ReconfirmarIdentidade";

// PERM-19: a ÚNICA janela de confirmação de ação perigosa. É a mesma da reconfirmação de identidade (ui/ReconfirmarIdentidade);
// aqui só se liga ao desafio do servidor: prova o método, recebe a prova e devolve para o cliente da API repetir a requisição.
const NOMES: Record<string, string> = {
  "config.grupos": "alterar grupos e permissões",
  "config.chaves_api": "gerenciar chaves de API",
  "config.mcp": "alterar o acesso dos agentes",
  "fiscal.notas.cancelar": "cancelar uma nota fiscal",
  "financeiro.baixar": "baixar um título",
  "estoque.ajustes.zerar": "zerar o estoque",
  "config.fechamento.excecao": "abrir uma exceção do fechamento",
  "config.contabilidade": "alterar a contabilidade",
  "config.empresa": "alterar os dados da empresa",
  "cadastros.clientes.exportar": "exportar os clientes",
};

export default function ConfirmacaoReforcada() {
  const fila = useArmazem(filaConfirmacao);
  const pedido = fila[0];
  if (!pedido) return null;
  const { problema } = pedido;
  const desafio = problema.desafio_id ?? "";
  const metodos = (problema.metodos ?? []) as MetodoConfirmacao[];
  const oQue = problema.acao ? NOMES[problema.acao] : undefined;
  return (
    <ReconfirmarIdentidade
      key={desafio}
      titulo="Confirmação de identidade"
      acao="Confirmar"
      prefixo="conf"
      metodos={metodos}
      texto={oQue ? `Para ${oQue}, confirme a sua identidade.` : (problema.detail ?? "Esta ação exige confirmação.")}
      fechar={() => concluirConfirmacao(null)}
      enviar={(c: CorpoReconfirmar) => api.call(api.client.POST("/auth/confirmar", { body: { desafio_id: desafio, metodo: c.metodo === "enviado" ? "codigo" : c.metodo, senha: c.senha, codigo: c.codigo } }))}
      aoConcluir={(r) => concluirConfirmacao((r as { prova?: string }).prova ?? null)}
    />
  );
}
