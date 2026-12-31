// CEL-17A: os grupos curtos do índice de configurações no celular (desenho `config`) e o caminho de volta de cada seção.
// O computador não usa: lá a central agrupa pelas seções de `configIndice`.
import type { ConfigOpcao } from "./configIndice";

export type GrupoConfig = { id: string; titulo: string; descricao: string; rotas: string[] };

export const GRUPOS_CONFIG: GrupoConfig[] = [
  { id: "empresa", titulo: "Empresa", descricao: "Dados, lojas, marca e plano", rotas: ["/configurar", "/configuracoes/empresa", "/configuracoes/lojas", "/configuracoes/marca", "/plano"] },
  { id: "usuarios", titulo: "Usuários e acessos", descricao: "Usuários, grupos, equipes e segurança", rotas: ["/cadastros/funcionarios", "/configuracoes/grupos", "/configuracoes/equipes", "/configuracoes/delegacoes", "/configuracoes/seguranca", "/relatorios/logs"] },
  { id: "financeiro", titulo: "Financeiro e aprovações", descricao: "Condições, cobrança e limites", rotas: ["/configuracoes/condicoes-pagamento", "/configuracoes/cobranca", "/configuracoes/credito-preautorizado", "/configuracoes/alcada", "/configuracoes/fechamento", "/configuracoes/impostos-loja", "/vendas/flex"] },
  { id: "mensagens", titulo: "Mensagens e avisos", descricao: "E-mail, WhatsApp e resumo diário", rotas: ["/configuracoes/emails", "/configuracoes/canais-mensagem", "/configuracoes/avisos-email", "/configuracoes/resumo-diario", "/configuracoes/satisfacao"] },
  { id: "integracoes", titulo: "Integrações", descricao: "Canais, chaves e agentes", rotas: ["/configuracoes/integracoes", "/configuracoes/aplicativos", "/configuracoes/chaves-api", "/configuracoes/aprovacoes-mcp", "/configuracoes/webhooks", "/configuracoes/contabilidade"] },
  { id: "sistema", titulo: "Sistema", descricao: "Gerais, numerações e migração", rotas: ["/configuracoes/gerais", "/configuracoes/numeracoes", "/configuracoes/migracao-gestaoclick"] },
  // o que sobra do índice (auxiliares de módulo, fiscal, catálogo do vendedor) e o que for acrescentado depois cai aqui
  { id: "modulos", titulo: "Vendas, estoque e fiscal", descricao: "Impressão, numeração e notas fiscais", rotas: [] },
];

/** Telas que o celular alcançava pelas abas ou pelo menu do módulo e que a central do computador não lista. */
export const OPCOES_SO_DO_CELULAR: ConfigOpcao[] = [
  { titulo: "Delegação de acesso", descricao: "Transfira parte do seu acesso a outra pessoa por até 30 dias.", secao: "Empresa e acesso", to: "/configuracoes/delegacoes", palavras: "delegar férias substituto" },
  { titulo: "Logs do sistema", descricao: "Registro de quem fez o quê e quando.", secao: "Empresa e acesso", to: "/relatorios/logs", perm: "relatorios.logs.ver", palavras: "auditoria histórico" },
  { titulo: "Integrações", descricao: "Conectores com outros serviços.", secao: "Integrações", to: "/configuracoes/integracoes", perm: "integracoes.ver", palavras: "conectores" },
];

const semBusca = (to: string) => to.split("?")[0];
export const grupoDaRota = (to: string): GrupoConfig => GRUPOS_CONFIG.find((g) => g.rotas.includes(semBusca(to))) ?? GRUPOS_CONFIG[GRUPOS_CONFIG.length - 1];

/** Para onde o «voltar» de uma seção leva: a lista de cima (condição nova → condições) ou o grupo no índice. */
export function voltaDaSecao(caminho: string): { to: string; search?: Record<string, string> } {
  const partes = caminho.split("/").filter(Boolean);
  if (partes[0] === "configuracoes" && partes.length > 2) return { to: `/${partes.slice(0, 2).join("/")}` };
  return { to: "/configuracoes", search: { grupo: grupoDaRota(caminho).id } };
}
