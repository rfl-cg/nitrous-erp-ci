// Selo da situação fiscal da nota, um só para as telas de notas e para a coluna NF-e da lista de vendas (V-07).
// Fica fora de `pages/fiscal/comum` para a lista de vendas não levar junto o CSS e as abas do módulo Fiscal.

export const STATUS_NOTA: Record<string, { nome: string; cor: string }> = {
  rascunho: { nome: "Rascunho", cor: "cinza" },
  autorizada: { nome: "Autorizada", cor: "verde" },
  cancelada: { nome: "Cancelada", cor: "vermelho" },
  rejeitada: { nome: "Rejeitada", cor: "laranja" },
  denegada: { nome: "Denegada", cor: "vermelho" },
  inutilizada: { nome: "Inutilizada", cor: "cinza" },
};

/** X-33: autorizada com alerta da SEFAZ (cStat 120). A situação continua «autorizada» (filtros, relatórios, painel); muda só o selo. */
export const SELO_COM_ALERTA = { nome: "Autorizada com alerta", cor: "amarelo" };

/** Selo da situação da nota (lista e detalhe). */
export const seloNota = (n: { status: string; com_alerta?: boolean }) => (n.status === "autorizada" && n.com_alerta ? SELO_COM_ALERTA : STATUS_NOTA[n.status] ?? { nome: n.status, cor: "cinza" });

export function Selo({ s }: { s: { nome: string; cor: string } }) {
  return <span className={`status sit-${s.cor}`}>{s.nome}</span>;
}
