// TROCA-LOJA-63: um formulário pertence à loja em que foi aberto. Aqui fica essa loja (a que a tela mostrava quando a pessoa chegou nela).
// O cliente da API a manda em toda gravação (`X-Nitrous-Loja`); se a sessão já é de outra loja, o servidor recusa sem gravar nada
// (api/internal/platform/httpapi/loja_da_tela.go) e a janela de `shell/EscolhaLoja.tsx` pergunta o que fazer.
// A renovação do token sozinha nunca troca a loja da tela: só a pessoa (trocar no topo, abrir outra tela) ou uma tela sem nada digitado.
import type { Schemas } from "@nitrous/api-client";
import type { QueryClient } from "@tanstack/react-query";
import { CAMADA_GAVETA, camadaAberta } from "./atalhos";
import { esquecerPreenchido, FORMULARIOS, guardaRecusaria, preencheuAqui, SO_PARA_ACHAR, salvouOPreenchido } from "./digitado";
import { declaracoesDoToken } from "./jwt";
import { aoSalvarEmOutraLoja } from "./idempotencia";
import { salvaOFormulario } from "./salva-formulario";
import { criarArmazem } from "./store-externo";

type LojaDaTela = { id: string; nome: string; empresa: string; empresaNome: string };

/** O `lid` (loja) e o `tid` (empresa) do access token: onde o servidor vai gravar. Vazio se não der para ler. */
export function lojaDoToken(token: string | null): { loja: string; empresa: string } {
  const c = declaracoesDoToken(token);
  return { loja: typeof c.lid === "string" ? c.lid : "", empresa: typeof c.tid === "string" ? c.tid : "" };
}

let atual: LojaDaTela | null = null;
export const lojaDaTela = () => atual;
export const esquecerLojaDaTela = () => { atual = null; esquecerPreenchido(); };

/** A tela passa a ser desta loja. O nome sai da lista do «quem sou eu»; a empresa só vale se o token for mesmo desta loja. */
export function adotarLoja(id: string, me: Schemas["Me"] | undefined, token: string | null) {
  const t = lojaDoToken(token);
  const nome = me?.lojas?.find((l) => l.id === id)?.nome ?? (me?.loja_atual?.id === id ? me.loja_atual.nome : "") ?? "";
  const empresa = t.loja === id ? t.empresa : atual?.id === id ? atual.empresa : "";
  atual = { id, nome, empresa, empresaNome: me?.empresa ?? "" };
}

// ---- o que se perde ----

/**
 * Há um formulário aberto, mesmo que ninguém tenha digitado nele (registro em edição, cópia, preenchido pelo sistema).
 * `data-formulario`: a tela do celular cujos campos ficam em folhas fechadas, fora da página até a pessoa abrir uma.
 */
function temFormulario(): boolean {
  if (document.querySelector("[data-formulario]")) return true;
  return [...document.querySelectorAll("input:not([type=hidden]), select, textarea")].some((c) => c.closest(FORMULARIOS) && !c.closest(SO_PARA_ACHAR));
}

/** O endereço leva o id de um registro. */
const COM_ID = /\/[0-9a-f]{8}-[0-9a-f]{4}-/;
/** Telas com id no endereço que só leem: mostram os números da loja do topo, e por isso a acompanham. */
const SO_LEITURA = /^\/(relatorios|campo\/precos)(\/|$)/;

/** A tela é de um registro aberto (id no caminho, não na consulta) e tem formulário, mesmo que ninguém o tenha tocado. */
const preenchidaComRegistro = () =>
  !telaDaEmpresa(location.pathname) && !SO_LEITURA.test(location.pathname) && COM_ID.test(location.pathname) && temFormulario();

/**
 * Troca pelo topo, nesta aba: a tela passa para a loja nova. Fica de fora a preenchida com um registro e não tocada (TROCA-LOJA-63D):
 * ela continua na loja em que nasceu, e a gravação pergunta, como na troca feita em outra aba.
 */
export function adotarDepoisDaTroca(id: string, me: Schemas["Me"] | undefined, token: string | null) {
  if (atual && atual.id !== id && !temSemSalvar() && preenchidaComRegistro()) return;
  adotarLoja(id, me, token);
}

/** Há algo que a troca de loja pode perder: a guarda do formulário (useSaidaSegura) recusaria sair ou a pessoa preencheu algo aqui. */
export const temSemSalvar = () => guardaRecusaria() || preencheuAqui();

/** Uma gravação deu certo: o que estava digitado já foi salvo. */
export function gravou(caminho: string) {
  if (salvaOFormulario(caminho)) salvouOPreenchido();
}

/** Telas de cadastro e de ajuste da empresa: o que se grava nelas vale para a empresa inteira, qualquer que seja a loja. */
const telaDaEmpresa = (caminho: string) =>
  /^\/(cadastros|itens|configuracoes|configurar|primeiro-acesso)(\/|$)/.test(caminho) && !/^\/configuracoes\/(numeracoes|chaves-api|migracao-gestaoclick)/.test(caminho);

/** Telas de ajuste que mostram o que já é de uma loja: o que foi digitado nelas não vale em outra. */
const ajusteDaLoja = (caminho: string) => /^\/(configuracoes\/numeracoes|fiscal\/auxiliares|fiscal\/nfse\/configuracoes)(\/|$)/.test(caminho);

/** Só faz sentido levar o que foi digitado para a outra loja quando a tela não edita o que já é de uma loja. */
const podeLevar = (caminho: string) => !ajusteDaLoja(caminho) && (telaDaEmpresa(caminho) || !COM_ID.test(caminho));

// ---- as perguntas (a janela é carregada só quando há o que perguntar) ----

export type Escolha = "ficar" | "levar" | "descartar";
export type PedidoLoja =
  | { tipo: "salva"; detalhe: string; resolver: (outro: boolean) => void }
  | { tipo: "troca"; alvo: "loja" | "empresa"; atualNome: string; novoNome: string; levar: boolean; resolver: (e: Escolha) => void }
  // `ajuste`: tela de ajuste da própria loja; `nomeadas`: as lojas que o pedido recusado já cita; `grava`: ele salva o formulário
  | { tipo: "recusa"; tela: LojaDaTela; levar: boolean; ajuste: boolean; nomeadas: string[]; grava: boolean; resolver: (loja: string | null) => void };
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
export function perguntarLojaMudou(tela: string, nomeadas: string[] = [], caminho = ""): Promise<string | null> {
  // com a pergunta da troca na tela, uma gravação de fundo recusada não a atropela: ela segue recusada
  if (pedidoLoja.obter()?.tipo === "troca") return Promise.resolve(null);
  return (recusa ??= perguntar<string | null>({
    tipo: "recusa",
    tela: atual?.id === tela ? atual : { id: tela, nome: "", empresa: "", empresaNome: "" },
    levar: podeLevar(location.pathname),
    ajuste: ajusteDaLoja(location.pathname),
    nomeadas,
    grava: salvaOFormulario(caminho),
  }).finally(() => { recusa = null; }));
}

// TROCA-LOJA-63B: a operação já foi salva em outra loja; só salva outro registro quem disser que quer
aoSalvarEmOutraLoja((detalhe) => (pedidoLoja.obter() ? Promise.resolve(false) : perguntar<boolean>({ tipo: "salva", detalhe })));

/** A tela passa a gravar na loja que ela mostra, quando a do «quem sou eu» é outra que a adotada (ligado junto com o resto, abaixo). */
let readotar = () => {};
export function acompanharLoja(mostrada: string) {
  if (atual && atual.id !== mostrada) readotar();
}

/** Liga quem decide de que loja é a tela: a chegada do «quem sou eu» e a mudança de rota. */
export function ligarLojaDaTela(qc: QueryClient, aoMudarDeRota: (fn: () => void) => void, token: () => string | null) {
  const me = () => qc.getQueryData<Schemas["Me"]>(["me"]);
  const adotar = () => {
    const m = me();
    if (m?.loja_atual) adotarLoja(m.loja_atual.id, m, token());
  };
  readotar = adotar;
  // a tela nova é da loja que a pessoa está vendo no topo
  aoMudarDeRota(() => { esquecerPreenchido(); adotar(); });
  // o «quem sou eu» chegou ou mudou: a tela acompanha só quando não há nada a perder nela. De outra loja (outra aba trocou), um
  // formulário aberto continua na loja em que nasceu, e a gravação é recusada em vez de ir para a outra sem ninguém ver.
  qc.getQueryCache().subscribe((ev) => {
    if (ev.type !== "updated" || ev.action.type !== "success" || ev.query.queryKey[0] !== "me") return;
    if (atual && (temSemSalvar() || camadaAberta(document, CAMADA_GAVETA) || (me()?.loja_atual?.id !== atual.id && temFormulario()))) return;
    adotar();
  });
}
