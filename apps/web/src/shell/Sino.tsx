import { Bell } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useRef, useState, type RefObject } from "react";
import { msgFixa } from "../lib/erro";
import { usePreferenciaUI } from "../lib/preferencias-ui";
import { api } from "../lib/session";
import { Num, Popover, Spinner, useConfirm, useToast } from "../ui/ui";

// O painel do sino é um chunk à parte: só o selo (uma consulta leve) fica no bundle inicial.
const SinoPainel = lazy(() => import("./SinoPainel"));

export const SELO_KEY = ["notificacoes", "selo"] as const;

/** Selo do sino: consulta leve a cada 60 s (só com a aba visível) e ao voltar para a aba; no erro, mantém o último número. */
export function useSelo() {
  // erro-silencioso: o selo mantém o último número (ver o comentário da função); o painel do sino mostra o erro de verdade
  const { data } = useQuery({
    queryKey: SELO_KEY,
    queryFn: () => api.call(api.client.GET("/notificacoes/nao-lidas")),
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
    staleTime: 30_000,
    retry: 1,
  });
  return data?.nao_lidas ?? 0;
}

export const textoSelo = (n: number) => (n > 99 ? "99+" : String(n));

/** Selo animado: fica montado por 180 ms depois de zerar (saída) e some do DOM em repouso. */
function Selo({ n }: { n: number }) {
  const [saindo, setSaindo] = useState(false);
  const ultimo = useRef(n);
  if (n > 0) ultimo.current = n;
  useEffect(() => {
    if (n > 0) return setSaindo(false);
    const t = setTimeout(() => setSaindo(false), 180);
    setSaindo(true);
    return () => clearTimeout(t);
  }, [n]);
  if (n === 0 && !saindo) return null;
  return (
    <span className={n > 0 ? "sino-selo" : "sino-selo sai"} data-testid={n > 0 ? "sino-selo" : undefined} aria-hidden>
      <Num n={ultimo.current} texto={textoSelo(ultimo.current)} className="sino-selo-in" />
    </span>
  );
}

export function Sino({ aoAbrir }: { aoAbrir?: () => void } = {}) {
  const n = useSelo();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [marcando, setMarcando] = useState(false);
  const gatilho = useRef<RefObject<HTMLButtonElement | null> | null>(null);
  // Aviso deslizante: quando o número de não lidas SOBE entre duas consultas (nunca na primeira carga), um aviso agrupado com «Ver».
  const [aviso] = usePreferenciaUI("aviso_notificacao", { ativo: true });
  const ligado = useRef(true);
  ligado.current = aviso.ativo !== false;
  const avisar = useRef<(novas: number) => void>(() => {});
  avisar.current = async (novas) => {
    let msg = novas > 1 ? `${novas} novos avisos` : "1 novo aviso";
    if (novas === 1) {
      try {
        const r = await api.call(api.client.GET("/notificacoes", { params: { query: { per_page: 1, ordem: "recentes", lida: "nao" } } }));
        if (r.items[0]?.titulo) msg = r.items[0].titulo;
      } catch {
        // melhor-esforço: sem título: fica «1 novo aviso»
      }
    }
    toast(msg, "ok", { rotulo: "Ver", aoTocar: () => { const b = gatilho.current?.current; if (b && b.getAttribute("aria-expanded") !== "true") b.click(); } }, { grupo: "notificacao" });
  };
  useEffect(() => {
    let antes: number | null = qc.getQueryData<{ nao_lidas: number }>(SELO_KEY)?.nao_lidas ?? null;
    let invalidado = false; // troca de loja (e marcar como lida) invalidam tudo: a próxima resposta só refaz a base, sem aviso
    return qc.getQueryCache().subscribe((ev) => {
      if (ev.type !== "updated" || ev.query.queryKey[0] !== SELO_KEY[0] || ev.query.queryKey[1] !== SELO_KEY[1]) return;
      if (ev.action.type === "invalidate") { invalidado = true; return; }
      if (ev.action.type !== "success") return;
      const n = (ev.query.state.data as { nao_lidas?: number } | undefined)?.nao_lidas;
      if (typeof n !== "number") return;
      const anterior = antes;
      const refazer = invalidado;
      antes = n;
      invalidado = false;
      if (!refazer && anterior !== null && n > anterior && ligado.current) avisar.current(n - anterior);
    });
  }, [qc]);
  // A confirmação mora aqui (e não no painel): clicar nela fecha o painel, e o pedido precisa continuar de pé.
  const marcarTodas = async (quantos: number) => {
    if (quantos > 1 && !(await confirm(`Marcar ${quantos > 99 ? "todos os" : quantos} avisos como lidos?`, "Os avisos permanecem na lista e deixam de ser contados no sino. Vale apenas para você.", "Marcar como lidos"))) return;
    setMarcando(true);
    try {
      await api.call(api.client.POST("/notificacoes/lidas", { body: {} }));
      await qc.invalidateQueries({ queryKey: ["notificacoes"] });
      toast("Avisos marcados como lidos.");
    } catch (e) {
      toast(msgFixa(e, "Não foi possível marcar os avisos como lidos."), "erro");
    } finally {
      setMarcando(false);
    }
  };
  return (
    <>
    <Popover
      align="right"
      className="notif sino-pop"
      titulo="Notificações"
      trigger={({ toggle, ref, open }) => {
        gatilho.current = ref;
        return (
        <button ref={ref} className="icon-btn sino-btn" aria-label={n > 0 ? `Notificações, ${n > 99 ? "mais de 99" : n} não lidas` : "Notificações"} title="Notificações" aria-expanded={open} aria-haspopup="dialog" onClick={() => { if (!open) aoAbrir?.(); toggle(); }} data-testid="sino">
          <Bell className="ic" />
          <Selo n={n} />
        </button>
        );
      }}
    >
      {(fechar) => (
        <Suspense fallback={<div className="sino-carregando"><Spinner /></div>}>
          <SinoPainel fechar={fechar} marcarTodas={marcarTodas} marcando={marcando} />
        </Suspense>
      )}
    </Popover>
    {node}
    </>
  );
}
