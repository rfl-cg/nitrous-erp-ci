// DUP-34: um só jeito de mostrar numa <img> um arquivo local ou um anexo protegido por login.
// A URL nasce no efeito (nunca no render) e é revogada ao trocar e ao desmontar.
import { useEffect, useState } from "react";
import { api } from "./session";
import { criarUrlLocal } from "./url-local";

/** URL local de um arquivo escolhido pelo usuário (foto num formulário). Troca de arquivo revoga a anterior. */
export function useUrlLocal(blob: Blob | File | null | undefined): string | null {
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    const u = criarUrlLocal(blob, URL);
    setUrl(u.url);
    return u.liberar;
  }, [blob]);
  return url;
}

/**
 * Baixa uma imagem protegida (a rota exige login) e devolve a URL local.
 * `origem` aceita `/anexos/{id}`, qualquer caminho da API (`/entregas/…`) ou o mesmo com o prefixo `/v1`.
 */
export function useImagemProtegida(origem: string | null | undefined, opcoes?: { ativo?: boolean }): { url: string | null; erro: boolean } {
  const [blob, setBlob] = useState<Blob | null>(null);
  const [erro, setErro] = useState(false);
  const ativo = opcoes?.ativo ?? true;
  useEffect(() => {
    setBlob(null);
    setErro(false);
    if (!origem || !ativo) return;
    let vivo = true;
    api
      .download(origem.startsWith("/v1/") ? origem.slice(3) : origem)
      .then(({ blob: b }) => vivo && setBlob(b))
      .catch(() => vivo && setErro(true));
    return () => {
      vivo = false;
    };
  }, [origem, ativo]);
  return { url: useUrlLocal(blob), erro };
}
