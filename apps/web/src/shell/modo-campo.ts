import { redirect } from "@tanstack/react-router";
import { qc } from "../lib/query-client";
import { can, meQuery, onSessionChange, type Me } from "../lib/session";

/**
 * Entrada do Modo vendedor (`/campo`, VC-02). Fica fora de `pages/campo` porque o roteador e a gaveta usam,
 * e eles estão no bundle inicial; a tela do campo é um chunk à parte.
 */

/** Quem pode montar pedido em campo: a mesma permissão de criar orçamento ou venda (sem permissão nova só para entrar). */
export const PERM_CAMPO = "vendas.orcamentos.criar|vendas.vendas.criar";
/** Quem entrega (LX-07) também usa o Modo vendedor, só para as Entregas: carga, rota e prova funcionam sem sinal. */
export const PERM_ENTREGAS = "vendas.entregas.editar|vendas.entregas.criar";
export const podeEntregar = (me?: Me) => can(me, PERM_ENTREGAS);
export const podeUsarCampo = (me?: Me) => can(me, PERM_CAMPO) || can(me, PERM_ENTREGAS);

/**
 * «Perfil vendedor»: quem vende mas não vê as vendas dos outros (sem `vendas.comissoes.todos`).
 * É a mesma regra que o Painel usa para escolher o modelo «Vendedor (meu dia)» (`painel.modeloDoPerfil`), sem campo novo no grupo.
 * Dono, administração e gerente têm essa permissão (ou o curinga) e por isso abrem o ERP completo.
 */
export const ehVendedor = (me?: Me) => podeUsarCampo(me) && can(me, "vendas.vendas.ver") && !can(me, "vendas.comissoes.todos");

// ONB-03: quem acabou de entrar por convite cai no fluxo curto, uma vez por entrada no app (também no computador).
let conviteVisto = false;
/** «Configurar o Nitrous» já está aberto para o convidado: o Início não o traz de novo nesta entrada. */
export const marcarConviteVisto = () => {
  conviteVisto = true;
};

// A abertura direta vale uma vez por entrada no app (carregar a página ou entrar de novo): na primeira vez que a rota «/» abre.
// Depois disso quem vai a «Início» fica no Início.
let pendente = true;
onSessionChange(() => {
  pendente = true; // a sessão acabou: o próximo login é uma entrada nova
  conviteVisto = false;
});

/**
 * `beforeLoad` da rota `/`: o convidado que ainda não passou pelo fluxo curto vai para «/configurar»; o vendedor no celular ou no
 * tablet abre direto em `/campo`.
 */
export async function entradaCampo() {
  if (conviteVisto && !pendente) return;
  // a mesma consulta das telas: se o «quem sou eu» já está na cache, não vai ao servidor de novo
  // melhor-esforço: sem o «quem sou eu» não dá para saber quem é; fica no Início, que faz a própria checagem da sessão
  const me = await qc.ensureQueryData(meQuery).catch(() => undefined);
  if (!conviteVisto && me?.convite_pendente) {
    conviteVisto = true;
    throw redirect({ to: "/configurar", replace: true }); // a abertura do Modo vendedor fica para quando ele voltar ao Início
  }
  if (!pendente) return;
  pendente = false;
  if (document.documentElement.dataset.ui !== "desktop" && ehVendedor(me)) throw redirect({ to: "/campo", replace: true });
}
