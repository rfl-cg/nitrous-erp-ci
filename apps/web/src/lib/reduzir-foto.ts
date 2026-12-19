// Foto da câmera reduzida antes de subir (saiu de `pages/campo/entregas-apoio.ts` no DUP-260: a prova de entrega é usada também no escritório).

/** Reduz a foto (lado maior 1280 px, JPEG 72%) para caber na fila sem sinal e no limite do servidor. */
export async function reduzirFoto(arquivo: File, lado = 1280, qualidade = 0.72): Promise<string> {
  // melhor-esforço: se `createImageBitmap` falhar a foto segue sem reduzir (a próxima linha lê o arquivo inteiro; se passar do limite, o servidor recusa e o envio vai para «revisão»)
  const bmp = await createImageBitmap(arquivo).catch(() => null);
  if (!bmp) return lerComoDataUrl(arquivo);
  const k = Math.min(1, lado / Math.max(bmp.width, bmp.height));
  const c = document.createElement("canvas");
  c.width = Math.max(1, Math.round(bmp.width * k));
  c.height = Math.max(1, Math.round(bmp.height * k));
  c.getContext("2d")!.drawImage(bmp, 0, 0, c.width, c.height);
  bmp.close?.();
  return c.toDataURL("image/jpeg", qualidade);
}

const lerComoDataUrl = (f: File) =>
  new Promise<string>((ok, erro) => {
    const r = new FileReader();
    r.onload = () => ok(String(r.result));
    r.onerror = () => erro(r.error);
    r.readAsDataURL(f);
  });
