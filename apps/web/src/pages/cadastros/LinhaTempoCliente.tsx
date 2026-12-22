import { CalendarBlank, ChatCircle, ClipboardText, CurrencyDollar, MapPin, Note, Receipt, ShoppingCart, Target, type Icon } from "@phosphor-icons/react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { diaISO, fmtDiaISO, fmtHora, somaDias } from "../../lib/datas";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { Button, Empty, Input, Spinner } from "../../ui/ui";
import "./linha-tempo.css";

// CRM-G01: a linha do tempo única do cliente (ficha do computador). Os fatos vêm do servidor, já filtrados pelas permissões de
// cada módulo; aqui só se escolhe o tipo e o período e se rola (cursor, 30 por vez).

const ICONES: Record<string, Icon> = {
  vendas: ShoppingCart,
  fiscal: Receipt,
  financeiro: CurrencyDollar,
  visitas: MapPin,
  oportunidades: Target,
  execucao: ClipboardText,
  agenda: CalendarBlank,
  mensagens: ChatCircle,
  notas: Note,
};

const hora = (iso: string) => fmtHora(iso);
const diaChave = (iso: string) => diaISO(iso, null); // AAAA-MM-DD no fuso do navegador

function rotuloDia(chave: string) {
  const hoje = diaISO(new Date(), null);
  if (chave === hoje) return "Hoje";
  if (chave === somaDias(hoje, -1)) return "Ontem";
  return fmtDiaISO(chave);
}

export function LinhaTempoCliente({ id }: { id: string }) {
  const [tipos, setTipos] = useState<string[]>([]);
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const fim = useRef<HTMLDivElement>(null);

  const q = useInfiniteQuery({
    queryKey: ["clientes", "linha-do-tempo", id, tipos.join(","), de, ate],
    initialPageParam: "",
    queryFn: ({ pageParam }) =>
      api.call(
        api.client.GET("/clientes/{id}/linha-do-tempo", {
          params: { path: { id }, query: { tipos: tipos.join(","), de, ate, cursor: pageParam, limite: 30 } },
        }),
      ),
    getNextPageParam: (ultima) => ultima.proximo_cursor || undefined,
  });

  // rolagem infinita: o sentinela no fim da lista pede a próxima página; o botão serve de reserva (teclado e leitor de tela)
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = q;
  useEffect(() => {
    const el = fim.current;
    if (!el || !hasNextPage || typeof IntersectionObserver === "undefined") return;
    const o = new IntersectionObserver((e) => e[0]?.isIntersecting && !isFetchingNextPage && void fetchNextPage(), { rootMargin: "240px" });
    o.observe(el);
    return () => o.disconnect();
  }, [hasNextPage, isFetchingNextPage, fetchNextPage]);

  const itens = useMemo(() => (q.data?.pages ?? []).flatMap((p) => p.itens), [q.data]);
  const disponiveis = q.data?.pages[0]?.tipos_disponiveis ?? [];
  const grupos = useMemo(() => {
    const out: { dia: string; itens: typeof itens }[] = [];
    for (const it of itens) {
      const dia = diaChave(it.quando);
      const ult = out[out.length - 1];
      if (ult?.dia === dia) ult.itens.push(it);
      else out.push({ dia, itens: [it] });
    }
    return out;
  }, [itens]);

  const alternar = (t: string) => setTipos((atual) => (atual.includes(t) ? atual.filter((x) => x !== t) : [...atual, t]));
  const filtrando = tipos.length > 0 || !!de || !!ate;

  return (
    <section aria-label="Linha do tempo do cliente">
      <div className="lt-filtros">
        <div role="group" aria-label="Filtrar por tipo" style={{ display: "contents" }}>
          {disponiveis.map((t) => (
            <button key={t.chave} type="button" className={`chip${tipos.includes(t.chave) ? " on" : ""}`} aria-pressed={tipos.includes(t.chave)} onClick={() => alternar(t.chave)}>
              {t.rotulo}
            </button>
          ))}
        </div>
        <div className="lt-periodo">
          <label>
            De <Input type="date" value={de} max={ate || undefined} onChange={(e) => setDe(e.target.value)} aria-label="De" />
          </label>
          <label>
            até <Input type="date" value={ate} min={de || undefined} onChange={(e) => setAte(e.target.value)} aria-label="Até" />
          </label>
          {filtrando && (
            <Button
              className="sm"
              onClick={() => {
                setTipos([]);
                setDe("");
                setAte("");
              }}
            >
              Limpar
            </Button>
          )}
        </div>
      </div>

      {q.isLoading ? (
        <Spinner />
      ) : q.error ? (
        <Empty title="Não foi possível carregar a linha do tempo" text="Tente de novo em instantes." action={<Button onClick={() => void q.refetch()}>Tentar de novo</Button>} />
      ) : itens.length === 0 ? (
        <Empty
          icon={<CalendarBlank className="ic" style={{ width: 26, height: 26 }} />}
          title={filtrando ? "Nada neste filtro" : "Nada por aqui ainda"}
          text={filtrando ? "Tire um tipo ou amplie o período para ver mais." : "Pedidos, notas, títulos, visitas, mensagens e anotações deste cliente aparecem aqui, do mais recente ao mais antigo."}
        />
      ) : (
        <>
          {grupos.map((g) => (
            <div key={g.dia}>
              <h3 className="lt-dia">{rotuloDia(g.dia)}</h3>
              <ul className="lt-lista">
                {g.itens.map((it) => {
                  const Ico = ICONES[it.tipo] ?? Note;
                  return (
                    <li key={it.id} className={`lt-item ${it.tom}`}>
                      <span className="lt-ico" aria-hidden="true">
                        <Ico className="ic" />
                      </span>
                      <div className="lt-corpo">
                        <div className="lt-titulo">{it.link ? <Link to={it.link}>{it.titulo}</Link> : it.titulo}</div>
                        {it.detalhe && <div className="lt-detalhe">{it.detalhe}</div>}
                        <div className="lt-meta">
                          {hora(it.quando)}
                          {it.autor ? ` · ${it.autor}` : ""}
                        </div>
                      </div>
                      {it.valor != null && <span className="lt-valor">{brl(it.valor)}</span>}
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
          <div ref={fim} className="lt-mais">
            {isFetchingNextPage ? (
              <Spinner />
            ) : hasNextPage ? (
              <Button onClick={() => void fetchNextPage()}>Carregar mais</Button>
            ) : (
              <small style={{ color: "var(--text-3)" }}>Início do histórico</small>
            )}
          </div>
        </>
      )}
    </section>
  );
}
