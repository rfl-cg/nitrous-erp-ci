import { DownloadSimple } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { rotuloOnde } from "../../lib/contabOnde";
import { msgErroLeitura } from "../../lib/erro";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Button, Field, Input, Select, Spinner } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import "./divergencias.css";
import { ROTA_CORRIGIR_DIVERGENCIA, useDivergenciasFiscais } from "./divergenciasRegras";

// Fiscal › Divergências: a mesma conferência do portal do contador (/contador/conferencia/divergencias), vista pela empresa, de todas as lojas.
// Reusa as checagens do SPED e o rótulo «onde corrigir» do portal; aqui o botão leva à tela da empresa em que se corrige.

const DivergenciasCelular = lazy(() => import("./celular/DivergenciasCelular"));

/** Fiscal › Divergências (empresa, `fiscal.notas.ver`). */
export function DivergenciasFiscais() {
  return <VistaPorModo celular={<DivergenciasCelular />} mesa={<DivergenciasFiscaisDeMesa />} />;
}

function DivergenciasFiscaisDeMesa() {
  const s = useDivergenciasFiscais();
  const r = s.r;
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Divergências do cadastro fiscal</h1>
        </div>
      </div>
      {/* UX-51: sem as lojas o filtro mostraria só «Todas as lojas», como se a empresa tivesse uma só */}
      <ErroApoio consultas={[[s.lojas, OQUE.lojas]]} />
      <p className="dv-ajuda">As conferências do SPED na geração do arquivo, exibidas antecipadamente. A correção dos cadastros resolve as pendências.</p>
      <section className="dv" data-testid="divergencias">
        <div className="dv-filtros">
          <Field label="Competência"><Input type="month" value={s.mes} onChange={(e) => e.target.value && s.setMes(e.target.value)} data-testid="dv-mes" /></Field>
          <Field label="Loja"><Select value={s.loja} onChange={(e) => s.setLoja(e.target.value)} options={[{ value: "", label: "Todas as lojas" }, ...(s.lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} data-testid="dv-loja" /></Field>
          <Button onClick={s.csv} carregando={s.baixando} disabled={!r || r.itens.length === 0} data-testid="dv-csv"><DownloadSimple size={16} /> Baixar CSV</Button>
        </div>
        {s.q.isPending ? <Spinner /> : s.q.error || !r ? <div className="dv-erro" role="alert">{msgErroLeitura(s.q.error, "Não foi possível carregar as divergências.")}</div> : (
          <>
            <div className="dv-resumo" data-testid="dv-resumo">
              <div><b data-testid="dv-total">{r.itens.length}</b><small>divergências</small></div>
              <div><b data-testid="dv-bloq">{r.bloqueantes}</b><small>bloqueiam o SPED</small></div>
              <div><b>{r.avisos}</b><small>avisos</small></div>
            </div>
            {r.itens.length === 0 && <p className="dv-ok">Nenhuma divergência no cadastro fiscal deste mês.</p>}
            {r.itens.length > 0 && (
              <ul className="dv-lista" data-testid="dv-lista">
                {r.itens.map((d, i) => (
                  <li key={`${d.codigo}-${d.referencia}-${i}`}>
                    <div>
                      <b>{d.referencia || d.loja || rotuloOnde[d.onde]}</b>
                      <small>{d.texto}{d.loja && (s.lojas.data?.length ?? 0) > 1 ? ` · ${d.loja}` : ""}</small>
                    </div>
                    <span className={`dv-grav ${d.gravidade}`}>{d.gravidade === "bloqueante" ? "Bloqueia o SPED" : "Aviso"}</span>
                    <Link to={ROTA_CORRIGIR_DIVERGENCIA[d.onde] ?? "/fiscal/nfe"} className="btn" data-testid="dv-corrigir">Corrigir em {rotuloOnde[d.onde] ?? d.onde}</Link>
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </section>
    </>
  );
}
