import { Package } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { api } from "../../lib/session";
import { useQuandoPerto } from "../../lib/quando-perto";

// Miniaturas do catálogo: uma busca por foto (`/campo/foto/{id}?w=…`), guardada em memória enquanto o app está aberto.
// Por que não usa `useImagemProtegida` (lib/imagem, DUP-34): aqui a URL é de propósito guardada por `id:w` e NÃO revogada, para a lista do campo reaproveitar a miniatura durante a sessão.
// Só baixa quando a foto aparece na tela. O cache que sobrevive offline é o do VC-08.
const urls = new Map<string, Promise<string | null>>();

function carregar(id: string, w: number) {
  const chave = `${id}:${w}`;
  let p = urls.get(chave);
  if (!p) {
    p = api
      .download(`/campo/foto/${id}?w=${w}`)
      // blob-url:ok cache de módulo por id:w, sem revogar de propósito (a lista do campo reaproveita a miniatura na sessão)
      .then(({ blob }) => URL.createObjectURL(blob))
      .catch(() => {
        urls.delete(chave); // tenta de novo na próxima vez
        return null;
      });
    urls.set(chave, p);
  }
  return p;
}

/** Foto do produto numa caixa de tamanho fixo (sem salto de layout); sem foto, a caixa neutra. */
export function FotoProduto({ id, nome, w = 160, grande, cheia, reserva }: { id?: string | null; nome: string; w?: number; grande?: boolean; cheia?: boolean; /** Largura já baixada a usar se a de `w` não vier (sem sinal). */ reserva?: number }) {
  const caixa = useRef<HTMLSpanElement>(null);
  const [src, setSrc] = useState<string | null>(null);
  const visivel = useQuandoPerto(caixa, "200px", !!id);
  useEffect(() => {
    let vivo = true;
    setSrc(null);
    if (id && visivel) void carregar(id, w).then((u) => u ?? (reserva ? carregar(id, reserva) : null)).then((u) => vivo && setSrc(u));
    return () => {
      vivo = false;
    };
  }, [id, visivel, w, reserva]);
  return (
    <span ref={caixa} className={`cp-foto ${grande ? "grande" : ""} ${cheia ? "cheia" : ""}`} data-testid="campo-foto">
      {src ? <img src={src} alt={nome} decoding="async" /> : <Package className="ic" aria-hidden="true" />}
    </span>
  );
}
