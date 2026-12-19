// CRM-G08: a conta pura que aplica o rascunho da Visita ditada ao formulário do check-out. Fica à parte do React (e do `session`) para carregar no Node.
// O rascunho só PREENCHE: quem grava é o check-out de sempre, pelo toque da pessoa.
import { dataIsoValida } from "../../lib/validacao.ts";

export type RascunhoVisita = {
  resultado: string;
  motivos?: string[] | null;
  nota: string;
  proxima_visita: string;
};

export type CamposCheckout = { resultado: "pedido" | "sem_pedido" | null; motivos: string[]; nota: string; proxima: string };

/**
 * Preenche os campos do check-out. O que a fala não disse fica como a pessoa deixou: resultado desconhecido não apaga o que ela já escolheu,
 * a observação dita entra DEPOIS da que ela já digitou (nunca a substitui) e a data só muda se a fala trouxe uma. Os motivos vêm do servidor
 * só da lista; aqui eles ainda são conferidos contra a lista da tela, por segurança.
 */
export function aplicarRascunho(atual: CamposCheckout, r: RascunhoVisita, lista: readonly string[], maxNota = 500): CamposCheckout {
  const resultado = r.resultado === "pedido" || r.resultado === "sem_pedido" ? r.resultado : atual.resultado;
  const motivos = r.resultado === "sem_pedido" ? (r.motivos ?? []).filter((m) => lista.includes(m)) : r.resultado === "pedido" ? [] : atual.motivos;
  const dita = (r.nota ?? "").trim();
  const antes = atual.nota.trim();
  const nota = dita ? (antes ? `${antes} ${dita}` : dita).slice(0, maxNota) : atual.nota;
  const proxima = dataIsoValida(r.proxima_visita) ? r.proxima_visita : atual.proxima;
  return { resultado, motivos, nota, proxima };
}
