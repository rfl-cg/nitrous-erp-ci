import { concluirConfirmacao, filaConfirmacao } from "../lib/confirmacao-reforcada";
import { api } from "../lib/session";
import { useArmazem } from "../lib/store-externo";
import { type CorpoReconfirmar, type MetodoConfirmacao, ReconfirmarIdentidade } from "../ui/ReconfirmarIdentidade";

// PERM-19: a ÚNICA janela de confirmação de ação perigosa. É a mesma da reconfirmação de identidade (ui/ReconfirmarIdentidade);
// aqui só se liga ao desafio do servidor: prova o método, recebe a prova e devolve para o cliente da API repetir a requisição.
const NOMES: Record<string, string> = {
  "config.grupos": "mudar grupos e permissões",
  "config.chaves_api": "mexer nas chaves de API",
  "config.mcp": "mudar o acesso dos agentes",
  "fiscal.notas.cancelar": "cancelar uma nota fiscal",
  "financeiro.baixar": "baixar um título",
  "estoque.ajustes.zerar": "zerar o estoque",
  "config.fechamento.excecao": "abrir uma exceção do fechamento",
  "config.contabilidade": "mudar a contabilidade",
  "config.empresa": "mudar os dados da empresa",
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
      titulo="Confirme que é você"
      acao="Confirmar"
      prefixo="conf"
      metodos={metodos}
      texto={oQue ? `Para ${oQue}, confirme que é você.` : (problema.detail ?? "Esta ação pede uma confirmação.")}
      fechar={() => concluirConfirmacao(null)}
      enviar={(c: CorpoReconfirmar) => api.call(api.client.POST("/auth/confirmar", { body: { desafio_id: desafio, metodo: c.metodo === "enviado" ? "codigo" : c.metodo, senha: c.senha, codigo: c.codigo } }))}
      aoConcluir={(r) => concluirConfirmacao((r as { prova?: string }).prova ?? null)}
    />
  );
}
