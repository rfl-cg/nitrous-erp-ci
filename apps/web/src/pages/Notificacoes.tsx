import "../shell/notificacoes.css";
import "./notificacoes-pagina.css";
import { Checks, GearSix } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { CATEGORIAS, IMPORTANCIAS } from "../shell/notificacoes-comum";
import { VistaPorModo } from "../lib/estado-da-tela";
import { Input, Select } from "../ui/ui";
import { useModoUI } from "../shell/modo-ui";
import { ComMicrofone } from "../ui/Microfone";
import { EstadosDosAvisos, ListaDeAvisos, PERIODOS, RodapeDosAvisos, useNotificacoes } from "./useNotificacoes";

const NotificacoesCelular = lazy(() => import("./celular/NotificacoesCelular"));

/** A lista completa dos avisos do sino (W-02): filtros, busca, grupos por dia, não lidas em destaque. */
export function Notificacoes() {
  return <VistaPorModo celular={<NotificacoesCelular />} mesa={<NotificacoesDeMesa />} />;
}

function NotificacoesDeMesa() {
  const toque = useModoUI() !== "desktop";
  const st = useNotificacoes();
  const { me, busca, setBusca, naoLidas, setNaoLidas, categoria, setCategoria, importancia, setImportancia, loja, setLoja, periodo, setPeriodo, data, todas, marcarTodas, mudou, node } = st;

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

      <EstadosDosAvisos st={st} />
      <ListaDeAvisos st={st} />
      <RodapeDosAvisos st={st} />
      {node}
    </div>
  );
}
