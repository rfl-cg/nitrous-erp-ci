// Foto da câmera reduzida antes de subir (saiu de `pages/campo/entregas-apoio.ts` no DUP-260: a prova de entrega é usada também no escritório).

/** Reduz a foto (lado maior 1280 px, JPEG 72%) para caber na fila sem sinal e no limite do servidor. */
export async function reduzirFoto(arquivo: File, lado = 1280, qualidade = 0.72): Promise<string> {
  // melhor-esforço: se `createImageBitmap` falhar a foto segue sem reduzir (a próxima linha lê o arquivo inteiro; se passar do limite, o servidor recusa e o envio vai para «revisão»)
  const bmp = await createImageBitmap(arquivo).catch(() => null);
  if (!bmp) return lerComoDataUrl(arquivo);
  const c = canvasReduzido(bmp, lado);
  return c.toDataURL("image/jpeg", qualidade);
}

export const lerComoDataUrl = (f: File) =>
  new Promise<string>((ok, erro) => {
    const r = new FileReader();
    r.onload = () => ok(String(r.result));
    r.onerror = () => erro(r.error);
    r.readAsDataURL(f);
  });

/** Desenha uma vez. Cada consumidor escolhe o formato, a qualidade e a estratégia de falha. */
export function canvasReduzido(bmp: ImageBitmap, lado: number, minimo = 1) {
  try {
    const escala = Math.min(1, lado / Math.max(bmp.width, bmp.height));
    const c = document.createElement("canvas");
    c.width = Math.max(minimo, Math.round(bmp.width * escala));
    c.height = Math.max(minimo, Math.round(bmp.height * escala));
    const ctx = c.getContext("2d");
    if (!ctx) throw new Error("Não foi possível reduzir a foto.");
    ctx.drawImage(bmp, 0, 0, c.width, c.height);
    return c;
  } finally {
    bmp.close?.();
  }
}
