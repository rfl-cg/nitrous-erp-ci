// Arquivos recebidos pelo «Compartilhar» do celular (share_target do manifesto): o service worker os guarda neste cache e a tela do
// monitor os pega uma vez só. Sem service worker (ou fora do app instalado) simplesmente não há nada aqui.
export const CACHE_COMPARTILHADO = "nitrous-compartilhado";

export async function pegarCompartilhados(): Promise<{ arquivos: File[]; texto: string }> {
  const vazio = { arquivos: [] as File[], texto: "" };
  try {
    if (!("caches" in window) || !(await caches.has(CACHE_COMPARTILHADO))) return vazio;
    const c = await caches.open(CACHE_COMPARTILHADO);
    const out = { arquivos: [] as File[], texto: "" };
    for (const req of await c.keys()) {
      const res = await c.match(req);
      if (!res) continue;
      if (new URL(req.url).pathname.endsWith("/texto")) out.texto = await res.text();
      else out.arquivos.push(new File([await res.blob()], decodeURIComponent(new URL(req.url).pathname.split("/").pop() ?? "encarte"), { type: res.headers.get("Content-Type") ?? "" }));
      await c.delete(req);
    }
    return out;
  } catch {
    return vazio;
  }
}
