import { useEffect, useRef, useState } from "react";
import { FaixaErro } from "./ErroCarregar";

// Desafio Cloudflare Turnstile do cadastro (EMP-01). Só é montado quando a API informa a chave pública; o script da
// Cloudflare é carregado aqui, sob demanda, e nunca entra no bundle inicial.
const SCRIPT = "https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit";

type Api = {
  render(el: HTMLElement, opcoes: Record<string, unknown>): string;
  reset(id?: string): void;
  remove(id?: string): void;
};
declare global {
  interface Window {
    turnstile?: Api;
  }
}

let carregando: Promise<Api> | null = null;
function carregar(): Promise<Api> {
  if (window.turnstile) return Promise.resolve(window.turnstile);
  carregando ??= new Promise<Api>((ok, falha) => {
    const s = document.createElement("script");
    s.src = SCRIPT;
    s.async = true;
    const desistir = () => {
      carregando = null; // a próxima tentativa pede o script de novo
      s.remove();
      falha(new Error("turnstile"));
    };
    s.onload = () => (window.turnstile ? ok(window.turnstile) : desistir());
    s.onerror = desistir;
    document.head.appendChild(s);
  });
  return carregando;
}

/** `onToken` recebe o token (ou "" quando expira ou dá erro). Mude `reiniciar` para pedir um desafio novo (o token vale uma vez só). */
export default function Turnstile({ siteKey, onToken, reiniciar, acao = "cadastro" }: { siteKey: string; onToken: (t: string) => void; reiniciar: number; /** a ação do widget (data-action): o servidor recusa token de outra ação; o formulário de leads usa «lead» */ acao?: string }) {
  const caixa = useRef<HTMLDivElement>(null);
  const widget = useRef<string | undefined>(undefined);
  const cb = useRef(onToken);
  cb.current = onToken;
  // script bloqueado (bloqueador de anúncios, rede): sem o aviso, «Criar conta» ficaria apagado sem explicação
  const [falhou, setFalhou] = useState(false);
  const [tentativa, setTentativa] = useState(0);
  useEffect(() => {
    let vivo = true;
    carregar()
      .then((api) => {
        if (!vivo || !caixa.current) return;
        widget.current = api.render(caixa.current, {
          sitekey: siteKey,
          action: acao,
          language: "pt-br",
          theme: getComputedStyle(caixa.current).colorScheme.includes("dark") ? "dark" : "light", // o da tela onde está (a entrada é sempre escura), não o do sistema
          size: "flexible",
          callback: (t: string) => cb.current(t),
          "expired-callback": () => cb.current(""),
          "error-callback": () => cb.current(""),
        });
      })
      .catch(() => {
        if (!vivo) return;
        cb.current("");
        setFalhou(true);
      });
    return () => {
      vivo = false;
      if (widget.current) window.turnstile?.remove(widget.current);
      widget.current = undefined;
    };
  }, [siteKey, tentativa, acao]);
  useEffect(() => {
    if (reiniciar > 0 && widget.current) window.turnstile?.reset(widget.current);
  }, [reiniciar]);
  if (falhou) {
    const tentar = () => {
      setFalhou(false);
      setTentativa((n) => n + 1);
    };
    return <FaixaErro refazer={tentar} texto="Não foi possível carregar a verificação de segurança. Desative o bloqueador de anúncios neste site e tente novamente." testid="turnstile-falhou" />;
  }
  return <div ref={caixa} className="turnstile" data-testid="turnstile" style={{ minHeight: 65 }} />;
}
