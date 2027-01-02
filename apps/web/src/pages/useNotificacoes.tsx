// O estado, a consulta e as ações da lista de avisos, e as partes que as duas vistas desenham igual (CEL-18).
import { Bell, Check } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { dataLocal } from "../lib/datas";
import { useDebouncedValor, usePaginaQueReinicia } from "../lib/debounce";
import { destino } from "../lib/destino";
import { useEstadoDaTela } from "../lib/estado-da-tela";
import { api, useMe } from "../lib/session";
import { CorpoAviso, grupoDoDia, type Notificacao } from "../shell/notificacoes-comum";
import { RodapePaginacao } from "../ui/Paginacao";
import { Empty, Spinner, useConfirm, useToast } from "../ui/ui";

export const PERIODOS = [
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

/** `grupoDe` diz como a vista junta os avisos: o celular por dia, o computador por Hoje, Ontem, Esta semana e Mais antigas. */
export function useNotificacoes(grupoDe: (iso: string) => string = grupoDoDia) {
  const { data: me } = useMe();
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [busca, setBusca] = useEstadoDaTela("notif:busca", "");
  const termo = useDebouncedValor(busca.trim(), 300);
  const [naoLidas, setNaoLidas] = useEstadoDaTela("notif:nao-lidas", false);
  const [categoria, setCategoria] = useEstadoDaTela("notif:categoria", "");
  const [importancia, setImportancia] = useEstadoDaTela("notif:importancia", "");
  const [loja, setLoja] = useEstadoDaTela("notif:loja", "");
  const [periodo, setPeriodo] = useEstadoDaTela("notif:periodo", "");
  const [page, setPage] = usePaginaQueReinicia(termo, useEstadoDaTela("notif:pagina", () => ({ busca: termo, page: 1 }))); // volta à 1 junto com a busca atrasada, sem consulta com a página velha

  const filtros = { busca: termo, naoLidas, categoria, importancia, loja, periodo, page };
  const { data, isPending, isError, refetch, isFetching, isPlaceholderData, isPaused } = useQuery({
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
    if (n > 1 && !(await confirm(`Marcar ${n > 99 ? "todos os" : n} avisos como lidos?`, "Os avisos permanecem na lista e deixam de ser contados no sino. Aplica-se apenas a você.", "Marcar como lidos", false, "Cancelar", true))) return;
    todas.mutate();
  };

  const grupos: { titulo: string; itens: Notificacao[] }[] = [];
  for (const n of data?.items ?? []) {
    const g = grupoDe(n.ocorrida_em);
    if (grupos.at(-1)?.titulo === g) grupos.at(-1)!.itens.push(n);
    else grupos.push({ titulo: g, itens: [n] });
  }
  const total = data?.total ?? 0;
  const filtrando = !!(termo || naoLidas || categoria || importancia || loja || periodo);
  const mudou = (f: () => void) => () => {
    f();
    setPage(1);
  };

  return {
    me, busca, setBusca, naoLidas, setNaoLidas, categoria, setCategoria, importancia, setImportancia, loja, setLoja, periodo, setPeriodo,
    page, setPage, data, isPending, isError, refetch, isFetching, isPlaceholderData,
    semConexao: isPaused && (!data || isPlaceholderData), lida, todas, abrir, marcarTodas, grupos, total, filtrando, mudou, node,
  };
}

type Estado = ReturnType<typeof useNotificacoes>;

/** Carregando, erro e vazio. */
export function EstadosDosAvisos({ st }: { st: Estado }) {
  const { isPending, isError, data, refetch, isFetching, filtrando } = st;
  return (
    <>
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
    </>
  );
}

/** Os avisos em grupos: um toque abre o registro; o não lido tem «Marcar como lida». */
export function ListaDeAvisos({ st }: { st: Estado }) {
  const { isPlaceholderData, grupos, abrir, lida } = st;
  return (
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
  );
}

export function RodapeDosAvisos({ st }: { st: Estado }) {
  const { data, page, total, setPage } = st;
  return (
    <>
      {data && data.items.length > 0 && (
        <RodapePaginacao pagina={page} total={total} tamanho={POR_PAGINA} paginar={setPage} texto={<>{total} {total === 1 ? "aviso" : "avisos"} · mantidos por 90 dias</>} testidTexto="notif-contagem" numero />
      )}
    </>
  );
}
