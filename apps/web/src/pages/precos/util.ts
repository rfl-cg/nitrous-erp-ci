// Monitor de preços dos concorrentes (LX-09): formatos e leitura de valores digitados.

import { brl } from "../../lib/format.ts";
import { dataCurta, fmtDiaISO, hojeISO } from "../../lib/datas.ts";
import { numeroPlano, paraCentavos, parseNum } from "../../lib/numeros.ts";

/** 199 → «R$ 1,99». */
export const brlCentavos = (c: number | null | undefined) => brl(c === null || c === undefined ? null : c / 100);

/** «1,99», «R$ 1.234,50» ou «1.99» → centavos (NaN se não for número). */
export function centavosDe(texto: string): number {
  const v = parseNum(texto.replace(/R\$|\s/g, ""));
  return Number.isFinite(v) ? paraCentavos(v) : NaN;
}

/** 199 → «1,99» (para o campo de edição). */
export const textoCentavos = (c: number) => numeroPlano(c / 100, 2);

/** Micro-dólares → «US$ 3,12». */
export function usd(micro: number) {
  const c = Math.round(micro / 10_000);
  return `US$ ${Math.floor(c / 100)},${String(c % 100).padStart(2, "0")}`;
}

/** «2026-11-26» → «26/11». Com ano: «26/11/2026». */
export function diaMes(iso?: string | null, ano = false) {
  if (!iso) return "";
  return ano ? fmtDiaISO(iso) : dataCurta(iso);
}

/** Pontos-base (1 % = 100) → «+25,1%». */
export function difPct(bp: number | null | undefined) {
  if (bp === null || bp === undefined) return "—";
  const v = numeroPlano(bp / 100, 1);
  return `${bp > 0 ? "+" : ""}${v}%`;
}

export { hojeISO };

/** Reduz a foto no aparelho (lado maior 1800 px, JPEG): envia menos e a IA gasta menos. Se não der, segue com o original. */
export async function reduzirImagem(arq: File): Promise<File> {
  if (!arq.type.startsWith("image/") || arq.type === "image/gif") return arq;
  try {
    const bmp = await createImageBitmap(arq);
    const k = Math.min(1, 1800 / Math.max(bmp.width, bmp.height));
    const c = document.createElement("canvas");
    c.width = Math.round(bmp.width * k);
    c.height = Math.round(bmp.height * k);
    c.getContext("2d")?.drawImage(bmp, 0, 0, c.width, c.height);
    bmp.close();
    const blob = await new Promise<Blob | null>((ok) => c.toBlob(ok, "image/jpeg", 0.85));
    if (!blob || blob.size >= arq.size) return arq;
    return new File([blob], arq.name.replace(/\.[^.]+$/, "") + ".jpg", { type: "image/jpeg" });
  } catch {
    return arq;
  }
}
