// Apoio das telas de entrega do Modo vendedor (LX-07): ponto de GPS e leitura do código na separação.
import { casarCodigo } from "../../lib/codigo-produto";
import type { Carga, ItemSeparacao, Ponto } from "../../lib/offline/entregas";

/** Lê o GPS sem travar: sem permissão, sem sinal ou demora (6 s), segue só com a hora. O valor é a hora do aparelho, para a prova valer offline. */
export function lerPonto(): Promise<Ponto> {
  const em = new Date().toISOString();
  return new Promise((ok) => {
    if (!("geolocation" in navigator)) return ok({ em });
    const fim = setTimeout(() => ok({ em }), 6500);
    try {
      navigator.geolocation.getCurrentPosition(
        (p) => (clearTimeout(fim), ok({ em, lat: p.coords.latitude, lng: p.coords.longitude, precisao_m: Math.round(p.coords.accuracy) })),
        () => (clearTimeout(fim), ok({ em })),
        { enableHighAccuracy: true, timeout: 6000, maximumAge: 30_000 },
      );
    } catch {
      clearTimeout(fim);
      ok({ em });
    }
  });
}

export type LinhaLeitura = { id: string; codigo_barras: string; codigo: string; ref: ItemSeparacao; parada: string };

/** As linhas da carga que ainda faltam separar, no formato que `casarCodigo` lê. */
export const linhasParaLer = (c: Carga): LinhaLeitura[] =>
  c.paradas.flatMap((p) => p.itens.map((i) => ({ id: i.id, codigo_barras: i.codigo_barras, codigo: "", ref: i, parada: p.id })));

/** Qual linha o código lido separa: a primeira ainda incompleta com esse código de barras (carga com a mesma mercadoria para dois clientes enche um de cada vez). */
export function acharLinha(c: Carga, lido: string): { linha?: LinhaLeitura; conhecido: boolean; codigo: string } {
  const todas = linhasParaLer(c);
  const r = casarCodigo(lido, todas);
  const ids = new Set(r.candidatos.map((x) => x.item.id));
  const com = todas.filter((l) => ids.has(l.id));
  const aberta = com.find((l) => Number(l.ref.separado) < Number(l.ref.quantidade));
  return { linha: aberta, conhecido: com.length > 0, codigo: r.codigo };
}

export const nomeLinha = (i: ItemSeparacao) => (i.variacao ? `${i.nome} · ${i.variacao}` : i.nome);
