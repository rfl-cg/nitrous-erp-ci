import { destino } from "../lib/destino";
import "../shell/notificacoes.css";
import { RodapePaginacao } from "../ui/Paginacao";
import { dataLocal } from "../lib/datas";
import "./notificacoes-pagina.css";
import { Bell, Check, Checks, GearSix } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { CATEGORIAS, CorpoAviso, grupoDoDia, IMPORTANCIAS, type Notificacao } from "../shell/notificacoes-comum";
import { api, useMe } from "../lib/session";
import { Empty, Input, Select, Spinner, useConfirm, useToast } from "../ui/ui";
import { useModoUI } from "../shell/modo-ui";
import { useDebouncedValor, usePaginaQueReinicia } from "../lib/debounce";
import { ComMicrofone } from "../ui/Microfone";

const PERIODOS = [
  { value: "", label: "Todo o período" },
  { value: "0", label: "Hoje" },
  { value: "7", label: "Últimos 7 dias" },
  { value: "30", label: "Últimos 30 dias" },
];
const POR_PAGINA = 25;

const desde = (dias: string) => {
  if (dias === "") return undefined;
  const d = new Date();
  d.setDate(d.getDate() - Number(dias));
  return dataLocal(d);
};

/** A lista completa dos avisos do sino (W-02): filtros, busca, grupos por dia, não lidas em destaque. */
export function Notificacoes() {
  const { data: me } = useMe();
  const toque = useModoUI() !== "desktop";
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [busca, setBusca] = useState("");
  const termo = useDebouncedValor(busca.trim(), 300);
  const [naoLidas, setNaoLidas] = useState(false);
  const [categoria, setCategoria] = useState("");
  const [importancia, setImportancia] = useState("");
  const [loja, setLoja] = useState("");
  const [periodo, setPeriodo] = useState("");
  const [page, setPage] = usePaginaQueReinicia(termo); // volta à 1 junto com a busca atrasada, sem consulta com a página velha

  const filtros = { busca: termo, naoLidas, categoria, importancia, loja, periodo, page };
  const { data, isPending, isError, refetch, isFetching, isPlaceholderData } = useQuery({
    queryKey: ["notificacoes", "lista", filtros],
    placeholderData: (anterior) => anterior,
    queryFn: () =>
      api.call(
        api.client.GET("/notificacoes", {
          params: {
            query: {
              ordem: "recentes",
              page,
              per_page: POR_PAGINA,
              busca: termo || undefined,
              lida: naoLidas ? "nao" : undefined,
              categoria: (categoria || undefined) as Notificacao["categoria"] | undefined,
              importancia: (importancia || undefined) as Notificacao["importancia"] | undefined,
              loja_id: loja || undefined,
              de: desde(periodo),
            },
          },
        }),
      ),
  });
  const recarregar = () => qc.invalidateQueries({ queryKey: ["notificacoes"] });
  const lida = useMutation({ mutationFn: (id: string) => api.call(api.client.POST("/notificacoes/{id}/lida", { params: { path: { id } } })), onSuccess: recarregar });
  const todas = useMutation({
    mutationFn: () => api.call(api.client.POST("/notificacoes/lidas", { body: {} })),
    onSuccess: async () => {
      await recarregar();
      toast("Avisos marcados como lidos.");
    },
  });

  const abrir = (n: Notificacao) => {
    if (!n.lida) lida.mutate(n.id);
    if (n.link) nav(destino(n.link));
  };
  const marcarTodas = async () => {
    const n = data?.nao_lidas ?? 0;
    if (n > 1 && !(await confirm(`Marcar ${n > 99 ? "todos os" : n} avisos como lidos?`, "Os avisos permanecem na lista e deixam de ser contados no sino. Aplica-se apenas a você.", "Marcar como lidos"))) return;
    todas.mutate();
  };

  const grupos: { titulo: string; itens: Notificacao[] }[] = [];
  for (const n of data?.items ?? []) {
    const g = grupoDoDia(n.ocorrida_em);
    if (grupos.at(-1)?.titulo === g) grupos.at(-1)!.itens.push(n);
    else grupos.push({ titulo: g, itens: [n] });
  }
  const total = data?.total ?? 0;
  const filtrando = !!(termo || naoLidas || categoria || importancia || loja || periodo);
  const mudou = (f: () => void) => () => {
    f();
    setPage(1);
  };

  return (
    <div className="notif-pagina">
      <div className="page-head reveal" data-m14={toque ? "" : undefined}>
        <div>
          <div className="eyebrow">Início</div>
          <h1>Notificações</h1>
        </div>
        <div className="actions">
          <Link to={"/comunicados" as never} className="btn" data-testid="notif-comunicados">
            Comunicados
          </Link>
          <Link to={"/notificacoes/preferencias" as never} className="btn" data-testid="notif-preferencias">
            <GearSix className="ic" /> Preferências
          </Link>
          <button type="button" className="btn" onClick={marcarTodas} disabled={!data?.nao_lidas || todas.isPending} data-testid="notif-marcar-todas">
            <Checks className="ic" /> Marcar todas como lidas
          </button>
        </div>
      </div>

      <div className="notif-filtros" role="search">
        <ComMicrofone aoTexto={setBusca}>
          <Input type="search" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar no título ou texto" aria-label="Buscar no título ou texto" data-testid="notif-busca" />
        </ComMicrofone>
        <button type="button" className={`chip ${naoLidas ? "on" : ""}`} aria-pressed={naoLidas} onClick={mudou(() => setNaoLidas((v) => !v))} data-testid="notif-nao-lidas">
          Não lidas {!!data?.nao_lidas && <b>{data.nao_lidas > 99 ? "99+" : data.nao_lidas}</b>}
        </button>
        <Select aria-label="Categoria" value={categoria} onChange={(e) => mudou(() => setCategoria(e.target.value))()} options={[{ value: "", label: "Categoria: todas" }, ...CATEGORIAS]} />
        <Select aria-label="Importância" value={importancia} onChange={(e) => mudou(() => setImportancia(e.target.value))()} options={[{ value: "", label: "Importância: todas" }, ...IMPORTANCIAS]} />
        {(me?.lojas.length ?? 0) > 1 && (
          <Select aria-label="Loja" value={loja} onChange={(e) => mudou(() => setLoja(e.target.value))()} options={[{ value: "", label: "Loja: todas" }, ...(me?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]} />
        )}
        <Select aria-label="Período" value={periodo} onChange={(e) => mudou(() => setPeriodo(e.target.value))()} options={PERIODOS} />
      </div>

      {isPending && (
        <div className="notif-estado">
          <Spinner />
        </div>
      )}
      {isError && !data && (
        <div className="notif-estado" role="alert" data-testid="notif-erro">
          <b>Não foi possível carregar os avisos.</b>
          <span>Verifique a conexão. Os avisos permanecem salvos.</span>
          <button type="button" className="btn" onClick={() => refetch()} disabled={isFetching}>
            Tentar novamente
          </button>
        </div>
      )}
      {data && data.items.length === 0 && (
        <Empty icon={<Bell className="ic big" />} title={filtrando ? "Nenhum aviso com esses filtros" : "Nenhum aviso pendente"} text={filtrando ? "Remova um filtro para ver mais avisos." : "Avisos que exigem atenção (nota rejeitada, conta a vencer, estoque baixo) aparecem aqui."} />
      )}
      <div className={isPlaceholderData ? "notif-carregando" : undefined} data-testid="notif-lista">
        {grupos.map((g) => (
          <section key={g.titulo} aria-label={g.titulo}>
            <h2 className="notif-grupo">{g.titulo}</h2>
            <div className="notif-itens">
              {g.itens.map((n) => (
                <div key={n.id} className="notif-linha">
                  <button type="button" className={`ni ${n.lida ? "" : "unread"}`} onClick={() => abrir(n)} data-testid="notif-aviso" data-lida={n.lida}>
                    <CorpoAviso n={n} />
                  </button>
                  {!n.lida && (
                    <button type="button" className="icon-btn notif-lida" onClick={() => lida.mutate(n.id)} aria-label={`Marcar como lida: ${n.titulo}`} title="Marcar como lida" data-testid="notif-marcar-lida">
                      <Check className="ic" />
                    </button>
                  )}
                </div>
              ))}
            </div>
          </section>
        ))}
      </div>

      {data && data.items.length > 0 && (
        <RodapePaginacao pagina={page} total={total} tamanho={POR_PAGINA} paginar={setPage} texto={<>{total} {total === 1 ? "aviso" : "avisos"} · mantidos por 90 dias</>} testidTexto="notif-contagem" numero />
      )}
      {node}
    </div>
  );
}
