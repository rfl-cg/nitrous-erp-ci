// TROCA-LOJA-63: um formulário pertence à loja em que foi aberto. Aqui fica essa loja (a que a tela mostrava quando a pessoa chegou nela).
// O cliente da API a manda em toda gravação (`X-Nitrous-Loja`); se a sessão já é de outra loja, o servidor recusa sem gravar nada
// (api/internal/platform/httpapi/loja_da_tela.go) e a janela de `shell/EscolhaLoja.tsx` pergunta o que fazer.
// A renovação do token sozinha nunca troca a loja da tela: só a pessoa (trocar no topo, abrir outra tela) ou uma tela sem nada digitado.
import type { Schemas } from "@nitrous/api-client";
import type { QueryClient } from "@tanstack/react-query";
import { CAMADA_GAVETA, camadaAberta } from "./atalhos";
import { criarArmazem } from "./store-externo";

type LojaDaTela = { id: string; nome: string; empresa: string; empresaNome: string };

/** O `lid` (loja) e o `tid` (empresa) do access token: onde o servidor vai gravar. Vazio se não der para ler. */
export function lojaDoToken(token: string | null): { loja: string; empresa: string } {
  try {
    const c = JSON.parse(atob(token!.split(".")[1]!.replace(/-/g, "+").replace(/_/g, "/"))) as { lid?: unknown; tid?: unknown };
    return { loja: typeof c.lid === "string" ? c.lid : "", empresa: typeof c.tid === "string" ? c.tid : "" };
  } catch {
    return { loja: "", empresa: "" };
  }
}

let atual: LojaDaTela | null = null;
export const lojaDaTela = () => atual;
export const esquecerLojaDaTela = () => { atual = null; preenchidoEm = ""; };
/** O que foi digitado já não conta (descartado de propósito ou salvo). */
export const esquecerPreenchido = () => { preenchidoEm = ""; };

/** A tela passa a ser desta loja. O nome sai da lista do «quem sou eu»; a empresa só vale se o token for mesmo desta loja. */
export function adotarLoja(id: string, me: Schemas["Me"] | undefined, token: string | null) {
  const t = lojaDoToken(token);
  const nome = me?.lojas?.find((l) => l.id === id)?.nome ?? (me?.loja_atual?.id === id ? me.loja_atual.nome : "") ?? "";
  const empresa = t.loja === id ? t.empresa : atual?.id === id ? atual.empresa : "";
  atual = { id, nome, empresa, empresaNome: me?.empresa ?? "" };
}

// ---- o que foi digitado ----

/** Onde há formulário: a página, o campo e as janelas e gavetas (que ficam fora da página). */
const FORMULARIOS = "main.page, main.cp-col, .cp-painel, .modal, aside.drawer";
/** Digitar aqui é procurar ou filtrar: não há o que perder. */
const SO_PARA_ACHAR = 'input[type="search"], [role="search"], .toolbar, [class*="filtro"], .cp-busca, .cv-busca, .fin-busca, .rel-busca, .conc-busca, .wh-busca, .op-busca, .rastro-busca, .pager, .roi-paginacao, table input[type="checkbox"]';
let preenchidoEm = "";
if (typeof document !== "undefined") {
  document.addEventListener("input", (e) => {
    const el = e.target as Element;
    if (e.isTrusted && el.closest?.(FORMULARIOS) && !el.closest(SO_PARA_ACHAR)) preenchidoEm = location.pathname;
  }, true);
}

/** Há um formulário aberto, mesmo que ninguém tenha digitado nele (registro em edição, cópia, preenchido pelo sistema). */
function temFormulario(): boolean {
  return [...document.querySelectorAll("input:not([type=hidden]), select, textarea")].some((c) => c.closest(FORMULARIOS) && !c.closest(SO_PARA_ACHAR));
}

/** Há algo que a troca de loja pode perder: a guarda do formulário (useSaidaSegura) recusaria sair ou a pessoa preencheu algo aqui. */
function temSemSalvar(): boolean {
  const saida = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(saida);
  return saida.defaultPrevented || preenchidoEm === location.pathname;
}

/** POST que não salva o formulário: de fundo (avisos, preferências, assistente), prévia, consulta, leitura ou envio de arquivo. */
const NAO_SALVA = /\/v1\/(notificacoes|eu|ia|auth)\/|previa|simula|calcular|conferir|consult|\/ler\b|ler-|transcrever|rascunho|anexos|fotos|arquivo/;
/** Uma gravação deu certo: o que estava digitado já foi salvo. */
export function gravou(caminho: string) {
  if (!NAO_SALVA.test(caminho)) preenchidoEm = "";
}

/** Telas de cadastro e de ajuste da empresa: o que se grava nelas vale para a empresa inteira, qualquer que seja a loja. */
const telaDaEmpresa = (caminho: string) =>
  /^\/(cadastros|itens|configuracoes|configurar|primeiro-acesso)(\/|$)/.test(caminho) && !/^\/configuracoes\/(numeracoes|chaves-api|migracao-gestaoclick)/.test(caminho);

/** Só faz sentido levar o que foi digitado para a outra loja quando a tela não edita um registro que já é de uma loja. */
const podeLevar = (caminho: string) => telaDaEmpresa(caminho) || !/\/[0-9a-f]{8}-[0-9a-f]{4}-/.test(caminho);

// ---- as perguntas (a janela é carregada só quando há o que perguntar) ----

export type Escolha = "ficar" | "levar" | "descartar";
export type PedidoLoja =
  | { tipo: "troca"; alvo: "loja" | "empresa"; atualNome: string; novoNome: string; levar: boolean; resolver: (e: Escolha) => void }
  | { tipo: "recusa"; tela: LojaDaTela; levar: boolean; resolver: (loja: string | null) => void };
export const pedidoLoja = criarArmazem<PedidoLoja | null>(null);

type SemResolver<P> = P extends unknown ? Omit<P, "resolver"> : never;
function perguntar<R>(pedido: SemResolver<PedidoLoja>): Promise<R> {
  return new Promise<R>((ok) => {
    pedidoLoja.definir({ ...pedido, resolver: (r: unknown) => { pedidoLoja.definir(null); ok(r as R); } } as PedidoLoja);
  });
}

/** Antes de trocar de loja ou de empresa: com algo digitado numa tela de loja, pergunta uma vez. */
export function perguntarTroca(alvo: "loja" | "empresa", novoNome: string, id?: string): Promise<Escolha> {
  // voltar para a loja da própria tela (o topo já mostrava outra) não perde nem muda nada
  if ((alvo === "loja" && (id === atual?.id || telaDaEmpresa(location.pathname))) || !temSemSalvar()) return Promise.resolve("levar");
  return perguntar<Escolha>({ tipo: "troca", alvo, atualNome: atual?.nome ?? "", novoNome, levar: alvo === "loja" && podeLevar(location.pathname) });
}

let recusa: Promise<string | null> | null = null;
/** O servidor recusou (409 «loja-mudou»): várias gravações ao mesmo tempo dividem a mesma pergunta. */
export function perguntarLojaMudou(tela: string): Promise<string | null> {
  // com a pergunta da troca na tela, uma gravação de fundo recusada não a atropela: ela segue recusada
  if (pedidoLoja.obter()?.tipo === "troca") return Promise.resolve(null);
  return (recusa ??= perguntar<string | null>({
    tipo: "recusa",
    tela: atual?.id === tela ? atual : { id: tela, nome: "", empresa: "", empresaNome: "" },
    levar: podeLevar(location.pathname),
  }).finally(() => { recusa = null; }));
}

/** Liga quem decide de que loja é a tela: a chegada do «quem sou eu» e a mudança de rota. */
export function ligarLojaDaTela(qc: QueryClient, aoMudarDeRota: (fn: () => void) => void, token: () => string | null) {
  const me = () => qc.getQueryData<Schemas["Me"]>(["me"]);
  const adotar = () => {
    const m = me();
    if (m?.loja_atual) adotarLoja(m.loja_atual.id, m, token());
  };
  // a tela nova é da loja que a pessoa está vendo no topo
  aoMudarDeRota(() => { preenchidoEm = ""; adotar(); });
  // o «quem sou eu» chegou ou mudou: a tela acompanha só quando não há nada a perder nela. De outra loja (outra aba trocou), um
  // formulário aberto continua na loja em que nasceu, e a gravação é recusada em vez de ir para a outra sem ninguém ver.
  qc.getQueryCache().subscribe((ev) => {
    if (ev.type !== "updated" || ev.action.type !== "success" || ev.query.queryKey[0] !== "me") return;
    if (atual && (temSemSalvar() || camadaAberta(document, CAMADA_GAVETA) || (me()?.loja_atual?.id !== atual.id && false && temFormulario()))) return;
    adotar();
  });
}
