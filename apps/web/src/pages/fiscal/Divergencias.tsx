import { DownloadSimple } from "@phosphor-icons/react";
import { mesAnterior, mesISO } from "../../lib/datas";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { rotuloOnde } from "../../lib/contabOnde";
import { msgErroLeitura } from "../../lib/erro";
import { api } from "../../lib/session";
import { Button, Field, Input, Select, Spinner } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import "./divergencias.css";
import { useLojas } from "../../lib/listas-apoio";

// Fiscal › Divergências: a mesma conferência do portal do contador (/contador/conferencia/divergencias), vista pela empresa, de todas as lojas.
// Reusa as checagens do SPED e o rótulo «onde corrigir» do portal; aqui o botão leva à tela da empresa em que se corrige.

const rotaDe: Record<string, string> = { fiscal: "/fiscal/nfe", cadastros: "/cadastros/clientes", itens: "/itens/produtos", compras: "/fiscal/notas-compras", financeiro: "/financeiro/contas-a-pagar" };


/** Fiscal › Divergências (empresa, `fiscal.notas.ver`). */
export function DivergenciasFiscais() {
  const lojas = useLojas();
  const { baixar, baixando } = useBaixarArquivo();
  const [mes, setMes] = useState(mesAnterior(mesISO(new Date(), null)));
  const [loja, setLoja] = useState("");
  const q = useQuery({ queryKey: ["divergencias-fiscais", mes, loja], retry: false, queryFn: () => api.call(api.client.GET("/fiscal/divergencias", { params: { query: { competencia: mes, loja_id: loja || undefined } } })) });
  const r = q.data;
  const csv = () => baixar(`/fiscal/divergencias/csv?competencia=${mes}${loja ? `&loja_id=${loja}` : ""}`, { falha: "Não foi possível baixar o CSV." });
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Divergências do cadastro fiscal</h1>
        </div>
      </div>
      {/* UX-51: sem as lojas o filtro mostraria só «Todas as lojas», como se a empresa tivesse uma só */}
      <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      <p className="dv-ajuda">As conferências do SPED na geração do arquivo, exibidas antecipadamente. A correção dos cadastros resolve as pendências.</p>
      <section className="dv" data-testid="divergencias">
        <div className="dv-filtros">
          <Field label="Competência"><Input type="month" value={mes} onChange={(e) => e.target.value && setMes(e.target.value)} data-testid="dv-mes" /></Field>
          <Field label="Loja"><Select value={loja} onChange={(e) => setLoja(e.target.value)} options={[{ value: "", label: "Todas as lojas" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} data-testid="dv-loja" /></Field>
          <Button onClick={csv} carregando={baixando} disabled={!r || r.itens.length === 0} data-testid="dv-csv"><DownloadSimple size={16} /> Baixar CSV</Button>
        </div>
        {q.isPending ? <Spinner /> : q.error || !r ? <div className="dv-erro" role="alert">{msgErroLeitura(q.error, "Não foi possível carregar as divergências.")}</div> : (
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
                      <small>{d.texto}{d.loja && (lojas.data?.length ?? 0) > 1 ? ` · ${d.loja}` : ""}</small>
                    </div>
                    <span className={`dv-grav ${d.gravidade}`}>{d.gravidade === "bloqueante" ? "Bloqueia o SPED" : "Aviso"}</span>
                    <Link to={rotaDe[d.onde] ?? "/fiscal/nfe"} className="btn" data-testid="dv-corrigir">Corrigir em {rotuloOnde[d.onde] ?? d.onde}</Link>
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
