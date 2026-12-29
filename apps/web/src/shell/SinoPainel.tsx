import { destino } from "../lib/destino";
import "./notificacoes.css";
import { ArrowClockwise, Bell, Checks } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { api, estadoEmailQuery } from "../lib/session";
import { Spinner } from "../ui/ui";
import { useAbasTeclado } from "../ui/useAbasTeclado";
import { CorpoAviso, type Notificacao } from "./notificacoes-comum";
import { ResumoSino } from "./ResumoSino";
import { useSelo } from "./Sino";

type Aba = "todas" | "nao" | "fiscal" | "estoque" | "financeiro";
const ABAS: { value: Aba; label: string }[] = [
  { value: "todas", label: "Todas" },
  { value: "nao", label: "Não lidas" },
  { value: "fiscal", label: "Fiscal" },
  { value: "estoque", label: "Estoque" },
  { value: "financeiro", label: "Financeiro" },
];

/** O painel do sino: as 6 últimas, abas por categoria, «marcar todas como lidas» e atalhos para a lista e as preferências. */
export default function SinoPainel({ fechar, marcarTodas, marcando }: { fechar: () => void; marcarTodas: (n: number) => void; marcando: boolean }) {
  const [aba, setAba] = useState<Aba>("todas");
  const abas = useAbasTeclado(ABAS.map((a) => a.value), aba, true);
  const selo = useSelo();
  // erro-silencioso: só decide se mostra o lembrete de confirmar o e-mail; sem resposta o lembrete não aparece e a lista segue
  const { data: confirmacao } = useQuery(estadoEmailQuery);
  const qc = useQueryClient();
  const nav = useNavigate();
  const { data, isPending, isError, refetch, isFetching } = useQuery({
    queryKey: ["notificacoes", "painel", aba],
    queryFn: () =>
      api.call(
        api.client.GET("/notificacoes", {
          params: { query: { per_page: 6, ordem: "recentes", lida: aba === "nao" ? "nao" : undefined, categoria: aba === "fiscal" || aba === "estoque" || aba === "financeiro" ? aba : undefined } },
        }),
      ),
    refetchOnMount: "always",
  });
  const recarregar = () => qc.invalidateQueries({ queryKey: ["notificacoes"] });
  const lida = useMutation({
    mutationFn: (id: string) => api.call(api.client.POST("/notificacoes/{id}/lida", { params: { path: { id } } })),
    onSuccess: recarregar,
  });
  const abrir = (n: Notificacao) => {
    if (!n.lida) lida.mutate(n.id);
    fechar();
    if (n.link) nav(destino(n.link));
  };
  return (
    <div className="sino-painel" role="dialog" aria-label="Notificações" data-testid="sino-painel">
      <div className="sino-topo">
        <b>Notificações</b>
        {selo > 0 && <span className="sino-novas" data-testid="sino-novas">{selo > 99 ? "99+" : selo} {selo === 1 ? "nova" : "novas"}</span>}
        <span className="sp" />
        <button type="button" className="btn ghost sm" onClick={() => marcarTodas(selo)} disabled={selo === 0 || marcando} data-testid="sino-marcar-todas">
          <Checks className="ic" /> Marcar todas como lidas
        </button>
      </div>
      <div className="sino-abas" role="tablist" aria-label="Filtrar avisos" {...abas.lista}>
        {ABAS.map((a) => (
          <button key={a.value} type="button" role="tab" aria-selected={aba === a.value} onClick={() => setAba(a.value)} {...abas.aba(a.value)}>
            {a.label}
          </button>
        ))}
      </div>
      <div className="sino-lista" aria-live="polite" {...abas.painel}>
        {confirmacao?.troca && (
          <Link className="ni unread" to="/confirmar-email" onClick={fechar}>
            <strong>Confirme seu novo e-mail</strong> {confirmacao.email}
          </Link>
        )}
        {isPending && (
          <div className="sino-vazio">
            <Spinner />
          </div>
        )}
        {isError && (
          <div className="sino-vazio" data-testid="sino-erro" role="alert">
            <b>Não foi possível carregar os avisos.</b>
            <span>Verifique a conexão. Os avisos continuam salvos.</span>
            <button type="button" className="btn sm" onClick={() => refetch()} disabled={isFetching}>
              <ArrowClockwise className="ic" /> Tentar novamente
            </button>
          </div>
        )}
        {data && data.items.length === 0 && (
          <div className="sino-vazio" data-testid="sino-vazio">
            <Bell className="ic big" />
            <b>{aba === "todas" || aba === "nao" ? "Nenhuma notificação" : "Nenhuma notificação nesta categoria"}</b>
            <span>Alertas que exigem atenção (nota rejeitada, conta vencendo, estoque baixo) são exibidos aqui.</span>
          </div>
        )}
        {data?.items.map((n, i) => n.aviso === "resumo_diario" && data.items.findIndex((x) => x.aviso === "resumo_diario") === i ? (
          <div key={n.id} className={`ni ni-resumo ${n.lida ? "" : "unread"}`} data-testid="sino-aviso" data-aviso="resumo_diario" data-sem-teclado="os botões do resumo, que o teclado alcança, também marcam como lido (o clique neles borbulha)" onClick={() => { if (!n.lida) lida.mutate(n.id); }}>
            <ResumoSino fechar={fechar} />
          </div>
        ) : (
          <button key={n.id} type="button" className={`ni ${n.lida ? "" : "unread"}`} onClick={() => abrir(n)} data-testid="sino-aviso">
            <CorpoAviso n={n} />
          </button>
        ))}
      </div>
      <div className="sino-rodape">
        <Link to={"/notificacoes/preferencias" as never} className="btn ghost sm" onClick={fechar}>
          Preferências
        </Link>
        <Link to={"/notificacoes" as never} className="btn sm" onClick={fechar} data-testid="sino-ver-todas">
          Ver todas
        </Link>
      </div>
    </div>
  );
}
