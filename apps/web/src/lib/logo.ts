import { useQuery } from "@tanstack/react-query";
import { api } from "./session";

/** A logomarca da loja como data URL («» quando não tem). Uma chave só, `["logo", loja]`: topo, faixa de lojas e telas dividem o cache. */
export function useLogoDaLoja(loja: string | undefined, /** Onde é enfeite: por quanto tempo a resposta vale sem pedir de novo. Enviar uma logomarca já invalida `["logo"]`. */ staleTime?: number) {
  // erro-silencioso: onde a logomarca é enfeite, sem resposta vale a marca desenhada; as telas de envio mostram o erro (`ErroCarregar`)
  return useQuery({ queryKey: ["logo", loja], enabled: !!loja, ...(staleTime !== undefined && { staleTime }), queryFn: () => api.call(api.client.GET("/lojas/{id}/logo", { params: { path: { id: loja! } } })) });
}

/** Recorta ao centro a logomarca já enviada (data URL) na proporção pedida e devolve o PNG pronto para reenviar. Usado por Marca e pelo «Configurar o Nitrous». */
export type ProporcaoLogo = "1:1" | "16:7";

export async function recortarLogo(src: string, proporcao: ProporcaoLogo): Promise<File> {
  const img = new Image();
  img.src = src;
  await img.decode();
  const r = proporcao === "1:1" ? 1 : 16 / 7;
  const nw = img.naturalWidth, nh = img.naturalHeight;
  const cw = nw / nh > r ? nh * r : nw, ch = nw / nh > r ? nh : nw / r;
  const canvas = document.createElement("canvas");
  canvas.width = Math.min(Math.round(cw), 1600);
  canvas.height = Math.round(canvas.width / r);
  canvas.getContext("2d")!.drawImage(img, (nw - cw) / 2, (nh - ch) / 2, cw, ch, 0, 0, canvas.width, canvas.height);
  const blob = await new Promise<Blob | null>((ok) => canvas.toBlob(ok, "image/png"));
  if (!blob) throw new Error("Não foi possível recortar a imagem.");
  return new File([blob], "logomarca.png", { type: "image/png" });
}
