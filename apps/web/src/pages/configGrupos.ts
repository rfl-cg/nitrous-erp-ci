// CEL-17A: os grupos curtos do índice de configurações no celular (desenho `config`) e o caminho de volta de cada seção.
// O computador não usa: lá a central agrupa pelas seções de `configIndice`.
import { modulos } from "../shell/modules";
import type { ConfigOpcao } from "./configIndice";

export type GrupoConfig = { id: string; titulo: string; descricao: string; rotas: string[] };

// Os nomes e as rotas vêm do menu (`shell/modules`): o índice do celular acrescenta a descrição e as telas fora do menu.
const COMPLEMENTO: Record<string, { id: string; descricao: string; fora?: string[] }> = {
  "Empresa": { id: "empresa", descricao: "Dados, lojas, marca e plano", fora: ["/configurar"] },
  "Usuários e acessos": { id: "usuarios", descricao: "Usuários, grupos, equipes e segurança", fora: ["/cadastros/funcionarios"] },
  "Financeiro e aprovações": { id: "financeiro", descricao: "Condições, cobrança e limites", fora: ["/configuracoes/impostos-loja", "/vendas/flex"] },
  "Mensagens e avisos": { id: "mensagens", descricao: "E-mail, WhatsApp e resumo diário" },
  "Conexões": { id: "integracoes", descricao: "Integrações, chaves e agentes", fora: ["/configuracoes/contabilidade"] },
  "Sistema": { id: "sistema", descricao: "Gerais, numerações e migração" },
};

export const GRUPOS_CONFIG: GrupoConfig[] = [
  ...(modulos.find((m) => m.id === "config")?.grupos ?? []).map((g) => {
    const { id, descricao, fora = [] } = COMPLEMENTO[g.titulo ?? ""] ?? { id: g.titulo ?? "", descricao: "" };
    return { id, titulo: g.titulo ?? "", descricao, rotas: [...g.itens.map((i) => i.to), ...fora] };
  }),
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
