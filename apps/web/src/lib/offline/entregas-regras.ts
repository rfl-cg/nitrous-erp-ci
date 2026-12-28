// TEST-93: as regras puras das entregas sem sinal (a cópia local de cada ação da rua e o corpo do envio), sem `session`, sem IndexedDB e sem fila:
// carregáveis no Node para o teste (`apps/web/tests/offline-entregas.test.mjs`). `lib/offline/entregas.ts` as reexporta, então nenhum import de fora mudou.
// O servidor decide a mesma coisa em Go (`api/internal/vendas/entregas*.go`); aqui é só para pintar a tela sem sinal.
import type { Schemas } from "@nitrous/api-client";
import { arred, decimalApi, numeroCasas, paraCentavos, qtd as qtdTexto } from "../numeros";

/** `montada_aqui`: montada neste aparelho, talvez para outro entregador (só existe na cópia local). */
export type Carga = Schemas["CargaEntrega"] & { montada_aqui?: boolean };
export type Parada = Schemas["ParadaEntrega"];
export type ItemSeparacao = Schemas["SeparacaoItemEntrega"];
export type Ponto = { em?: string; lat?: number; lng?: number; precisao_m?: number };

const ABERTAS = new Set(["separando", "pronta", "em_rota"]);

// ---------- Mudanças locais (a mesma regra do servidor, só para pintar a tela sem sinal) ----------

const q3 = (n: number) => n.toFixed(3);
const num = (s: string) => Number(s) || 0;
/** ROB-98: o separado depois de um passo (+1 do leitor, «Mais um», «Menos um»), preso entre 0 e a `quantidade` do pedido e com no máximo 3 casas (ROB-95):
 *  o servidor recusa passar do pedido (`rua.go:75`), então o aparelho só deixa de oferecer o que vai falhar (1.5 + 1 de 2.3 sobe 2.3, não 2.5). */
export const proximoSeparado = (atual: number, quantidade: number, passo: number) => arred(Math.min(Math.max(atual + passo, 0), Math.max(quantidade, 0)), 3);
export const completa = (c: Carga) => c.paradas.every((p) => p.itens.every((i) => num(i.separado) >= num(i.quantidade)));
export const encerrada = (p: Parada) => p.status === "entregue" || p.status === "nao_entregue";

export function recontar(c: Carga): Carga {
  const entregues = c.paradas.filter((p) => p.status === "entregue").length;
  const voltaram = c.paradas.filter((p) => p.status === "nao_entregue").length;
  const recebido = c.paradas.filter((p) => p.status === "entregue").reduce((a, p) => a + num(p.valor_recebido), 0);
  const status = c.status === "em_rota" && c.paradas.every(encerrada) ? "concluida" : c.status;
  return { ...c, status, entregues, nao_entregues: voltaram, recebido: recebido.toFixed(2) };
}

export const noFim = (c: Carga, id: string): Parada[] => {
  const outras = c.paradas.filter((p) => p.id !== id);
  const esta = c.paradas.find((p) => p.id === id)!;
  return [...outras, esta].map((p, i) => ({ ...p, ordem: i + 1 }));
};

export type Acao =
  | { tipo: "separar"; itens: Array<{ id: string; separado: number }> }
  | { tipo: "papel" }
  | { tipo: "sair" }
  | { tipo: "chegou"; parada: string; ponto: Ponto }
  | { tipo: "adiar"; parada: string; motivo?: string; ponto: Ponto }
  | { tipo: "nao-entregue"; parada: string; motivo: string; depois: "tentar_hoje" | "voltar"; foto?: string; ponto: Ponto }
  | { tipo: "entregar"; parada: string; recebeu_nome: string; foto?: string; assinatura?: string; forma?: FormaRecebimento; valor?: string; ponto: Ponto }
  | { tipo: "rota"; paradas: string[] };

// ROB-97: o aparelho só deixa de PINTAR o que o servidor recusa (409) ou não faz; o envio (`corpoDe`) sobe igual e quem decide continua sendo o servidor
// (o que ele recusar vai para «revisão», ROB-90). Cada guarda abaixo é a mesma condição que a tela já usa para esconder o botão (`cargaAberta`, `paradaAberta`).
const emSeparacao = (c: Carga) => c.status === "separando" || c.status === "pronta"; // rua.go:58: fora disso a separação não muda mais
const valido = (n: number) => Number.isFinite(n) && n >= 0; // rua.go:75: negativo ou não finito é 422

export function aplicarLocal(c: Carga, a: Acao): Carga {
  switch (a.tipo) {
    case "separar": {
      if (!emSeparacao(c)) return c;
      const m = new Map(a.itens.filter((i) => valido(i.separado)).map((i) => [i.id, i.separado]));
      if (m.size === 0) return c;
      const paradas = c.paradas.map((p) => ({ ...p, itens: p.itens.map((i) => (m.has(i.id) ? { ...i, separado: q3(Math.min(m.get(i.id)!, num(i.quantidade))) } : i)) }));
      const novo = { ...c, paradas };
      return { ...novo, status: completa(novo) ? "pronta" : "separando" };
    }
    case "papel": {
      if (!emSeparacao(c)) return c;
      const paradas = c.paradas.map((p) => ({ ...p, itens: p.itens.map((i) => ({ ...i, separado: i.quantidade })) }));
      return { ...c, paradas, conferida_papel: true, status: "pronta" };
    }
    case "sair":
      return c.status === "separando" || c.status === "pronta" ? { ...c, status: "em_rota", saiu_em: new Date().toISOString() } : c;
    case "rota": {
      if (!cargaAberta(c)) return c; // rua.go:193: carga concluída ou cancelada não muda a ordem
      const pos = new Map(a.paradas.map((id, i) => [id, i + 1]));
      return { ...c, paradas: c.paradas.map((p) => ({ ...p, ordem: pos.get(p.id) ?? p.ordem })).sort((x, y) => x.ordem - y.ordem) };
    }
    default:
      break;
  }
  // As ações da parada: carga concluída ou cancelada devolve 409 (rua.go:337, :384, :437; `entregar` só recusa a cancelada, :618).
  if (a.tipo === "entregar" ? c.status === "cancelada" : !cargaAberta(c)) return c;
  const atual = c.paradas.find((p) => p.id === a.parada);
  // `nao-entregue` e `entregar` em parada já encerrada: o servidor repete sem efeito ou responde 409 (rua.go:440-443, :624), nunca reabre nem sobrescreve.
  if (atual && (a.tipo === "nao-entregue" || a.tipo === "entregar") && encerrada(atual)) return c;
  // `adiar` só vale de «pendente» ou «chegou»; de outro estado o servidor não faz nada, nem muda a ordem (rua.go:386).
  if (atual && a.tipo === "adiar" && atual.status !== "pendente" && atual.status !== "chegou") return c;
  const iniciada: Carga = c.status === "separando" || c.status === "pronta" ? { ...c, status: "em_rota", saiu_em: c.saiu_em ?? new Date().toISOString() } : c;
  const agora = new Date().toISOString();
  const muda = (f: (p: Parada) => Parada): Carga => ({ ...iniciada, paradas: iniciada.paradas.map((p) => (p.id === (a as { parada: string }).parada ? f(p) : p)) });
  switch (a.tipo) {
    case "chegou":
      return muda((p) => (p.status === "pendente" || p.status === "adiada" ? { ...p, status: "chegou", chegou_em: a.ponto.em ?? agora } : p));
    case "adiar": {
      const m = muda((p) => (p.status === "pendente" || p.status === "chegou" ? { ...p, status: "adiada", motivo: a.motivo ?? "" } : p));
      return { ...m, paradas: noFim(m, a.parada) };
    }
    case "nao-entregue": {
      if (a.depois === "tentar_hoje") {
        const m = muda((p) => ({ ...p, status: "adiada", motivo: a.motivo, depois: "tentar_hoje" }));
        return { ...m, paradas: noFim(m, a.parada) };
      }
      return recontar(muda((p) => ({ ...p, status: "nao_entregue", motivo: a.motivo, depois: "voltar", concluida_em: a.ponto.em ?? agora, tem_foto: !!a.foto || p.tem_foto })));
    }
    case "entregar":
      return recontar(
        muda((p) => {
          const forma = p.a_receber !== "0.00" ? (a.forma ?? "") : "";
          const recebido = forma && forma !== "nao_recebi" ? (a.valor && a.valor.trim() ? decimalApi(a.valor) : p.a_receber) : "0.00";
          return { ...p, status: "entregue", recebeu_nome: a.recebeu_nome, forma_recebimento: forma, valor_recebido: Number(recebido).toFixed(2), concluida_em: a.ponto.em ?? agora, tem_foto: !!a.foto, tem_assinatura: !!a.assinatura };
        }),
      );
  }
}

export function corpoDe(a: Acao): { metodo: "POST" | "PUT"; sufixo: string; corpo?: unknown } {
  const p = (x: Ponto) => ({ em: x.em, lat: x.lat, lng: x.lng, precisao_m: x.precisao_m });
  switch (a.tipo) {
    case "separar":
      return { metodo: "PUT", sufixo: "/separacao", corpo: { itens: a.itens.map((i) => ({ id: i.id, separado: String(arred(i.separado, 3)) })) } }; // ROB-95: no máximo 3 casas, como o servidor exige (0.1 + 0.2 sobe como "0.3", não "0.30000000000000004")
    case "papel":
      return { metodo: "PUT", sufixo: "/separacao", corpo: { conferida_papel: true } };
    case "sair":
      return { metodo: "POST", sufixo: "/sair" };
    case "rota":
      return { metodo: "PUT", sufixo: "/rota", corpo: { paradas: a.paradas } };
    case "chegou":
      return { metodo: "POST", sufixo: `/paradas/${a.parada}/chegou`, corpo: p(a.ponto) };
    case "adiar":
      return { metodo: "POST", sufixo: `/paradas/${a.parada}/adiar`, corpo: { ...p(a.ponto), motivo: a.motivo } };
    case "nao-entregue":
      return { metodo: "POST", sufixo: `/paradas/${a.parada}/nao-entregue`, corpo: { ...p(a.ponto), motivo: a.motivo, depois: a.depois, foto: a.foto } };
    case "entregar":
      return { metodo: "POST", sufixo: `/paradas/${a.parada}/entregar`, corpo: { ...p(a.ponto), recebeu_nome: a.recebeu_nome, foto: a.foto, assinatura: a.assinatura, forma_recebimento: a.forma, valor_recebido: a.valor } };
  }
}

/** ROB-99: o maior `recebeu_nome` que o servidor aceita (`EntregarParadaInput.recebeu_nome`, `maxLength:"120"` em `api/internal/entregas/rua.go`).
 *  O teste `offline-entregas.test.mjs` confere esta constante com o `packages/api-client/openapi.json`. */
export const RECEBEU_NOME_MAX = 120;

// ROB-99: o texto de «Valor recebido» que o servidor aceita (`num.Moeda`, `rua.go:600-607`): só dígitos, com vírgula ou ponto decimal (milhar só com vírgula, em grupos de três),
// no máximo 12 dígitos inteiros; sem «R$», sem sinal. O que não casa o servidor responde «Número inválido» (422) e a entrega vai para «revisão».
const FORMATO_VALOR = /^(?:\d{1,12}|\d{1,3}(?:\.\d{3})+),\d+$|^\d{1,12}(?:\.\d+)?$/;

/** ROB-99: a mensagem de erro do «Valor recebido (vazio = tudo)» da prova de entrega, ou nada quando vale. A mesma regra do servidor (`rua.go:645-646`):
 *  vazio vale (= recebeu tudo); senão um valor com no máximo 2 casas, maior que zero e até o `aReceber`. Sem valor a receber (`0.00`) não há campo, então nunca erra.
 *  Compara em centavos inteiros (nada de `30.01 > 30` em ponto flutuante). Só impede de gravar na fila: o que sobe e o que o servidor decide não mudam. */
export function valorRecebidoValido(texto: string, aReceber: string | number): string | undefined {
  const devido = paraCentavos(Number(aReceber));
  if (!(devido > 0)) return undefined;
  const t = texto.trim();
  if (!t) return undefined;
  const limite = `Informe um valor maior que zero e até R$ ${numeroCasas(devido / 100, 2)}.`;
  if (!FORMATO_VALOR.test(t)) return limite;
  const n = decimalApi(t);
  if ((n.split(".")[1] ?? "").length > 2) return "Informe um valor monetário com no máximo 2 casas decimais.";
  const centavos = paraCentavos(Number(n));
  return centavos > 0 && centavos <= devido ? undefined : limite;
}

/** DUP-245: as formas de recebimento da prova de entrega, na ordem em que os botões as mostram (`ui/ProvaEntrega.tsx`, a mesma prova no aparelho do entregador e no quadro
 *  do escritório): `[valor que sobe, rótulo do botão]`. As chaves são o enum `forma_recebimento` do `EntregarParadaInput` (o `entregas-contrato.test.mjs` confere). */
export const FORMAS_RECEBIMENTO = [
  ["pix", "Pix"],
  ["dinheiro", "Dinheiro"],
  ["cartao", "Cartão"],
  ["nao_recebi", "Pagamento não recebido"],
] as const;
export type FormaRecebimento = (typeof FORMAS_RECEBIMENTO)[number][0];

/** DUP-245: os motivos de «Não entregue» que as duas telas oferecem como botões (o texto sobe como `motivo` do `NaoEntregueEntregaInput`). */
export const MOTIVOS_NAO_ENTREGUE = ["Cliente ausente", "Loja fechada", "Endereço não encontrado", "Mercadoria recusada", "Sem recursos para pagamento", "Outro"];

/** DUP-245: o campo «Valor recebido» só existe quando há valor a receber e a forma escolhida recebeu algo (nem vazia, nem «Não recebi»): fora daí o valor digitado não sobe. */
export const mostraValorRecebido = (receber: boolean, forma: FormaRecebimento | "") => receber && forma !== "" && forma !== "nao_recebi";

/** DUP-245: «a prova está pronta» para confirmar a entrega: quem recebeu (nome com algo além de espaços), uma prova (foto ou assinatura desenhada), a forma escolhida quando há valor
 *  a receber e o «Valor recebido» sem erro (`valorRecebidoValido`). A mesma regra do aparelho do entregador e do quadro do escritório; o servidor decide de novo ao receber. */
export const provaPronta = (p: { nome: string; foto?: string | null; assinatura?: string | null; receber: boolean; forma: FormaRecebimento | ""; erroValor?: string }): boolean =>
  !!p.nome.trim() && !!(p.foto || p.assinatura) && (!p.receber || !!p.forma) && !p.erroValor;

/** DUP-260: do que foi preenchido na prova de entrega ao que a tela mostra (`receber`, `mostraValor`, `erroValor`, `pronto`) e ao que sobe (`dados`): nome aparado, o que não se
 *  aplica vai `undefined` e o «Valor recebido» vai como foi digitado, sem os espaços das pontas (vazio = tudo). Usado pelo `useProvaEntrega` (`ui/ProvaEntrega.tsx`);
 *  o aparelho do entregador e o quadro do escritório só dão a cada campo o nome que o seu envio espera. */
export function lerProva(p: { aReceber: string; nome: string; foto: string | null; assinatura: string | null; forma: FormaRecebimento | ""; valor: string }) {
  const receber = Number(p.aReceber) > 0;
  const mostraValor = mostraValorRecebido(receber, p.forma); // o campo só existe aqui; fora daqui o valor digitado não sobe
  const erroValor = mostraValor ? valorRecebidoValido(p.valor, p.aReceber) : undefined; // ROB-99/UX-59: a mesma regra do servidor, dita antes de gravar na fila ou de enviar
  return {
    receber,
    mostraValor,
    erroValor,
    pronto: provaPronta({ nome: p.nome, foto: p.foto, assinatura: p.assinatura, receber, forma: p.forma, erroValor }),
    dados: {
      recebeu_nome: p.nome.trim(),
      foto: p.foto ?? undefined,
      assinatura: p.assinatura ?? undefined,
      forma: receber ? (p.forma as FormaRecebimento) : undefined,
      valor: (mostraValor && p.valor.trim()) || undefined,
    },
  };
}

/** UX-59: o aviso de quem bipou um item da separação, com as quantidades em pt-BR («+0,8 (2,5 de 3)»): nada de «+0.8» com ponto. */
export const textoBipe = (nome: string, antes: number, novo: number, pedido: number) => `${nome} +${qtdTexto(arred(novo - antes, 3))} (${qtdTexto(novo)} de ${qtdTexto(pedido)})`;

export const cargaAberta = (c: Carga) => ABERTAS.has(c.status);
export const paradaAberta = (p: Parada) => !encerrada(p);
export const resumoSeparacao = (c: Carga) => {
  const linhas = c.paradas.flatMap((p) => p.itens);
  const total = arred(linhas.reduce((a, i) => a + num(i.quantidade), 0), 3);
  const feitas = arred(linhas.reduce((a, i) => a + Math.min(num(i.separado), num(i.quantidade)), 0), 3);
  return { linhas: linhas.length, completas: linhas.filter((i) => num(i.separado) >= num(i.quantidade)).length, total, feitas };
};
