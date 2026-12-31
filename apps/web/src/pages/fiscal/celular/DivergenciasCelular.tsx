// Divergências do cadastro fiscal no celular (CEL-15B): resumo, filtros, gravidade e link direto para corrigir cada item.
import { CheckCircle, DownloadSimple } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { rotuloOnde } from "../../../lib/contabOnde";
import { msgErroLeitura } from "../../../lib/erro";
import { OQUE } from "../../../lib/nomes-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Button, Field, Input, Select } from "../../../ui/ui";
import { ROTA_CORRIGIR_DIVERGENCIA, useDivergenciasFiscais } from "../divergenciasRegras";
import { EstadoSemConexao15B } from "./comum-15b";
import "./cel-15b.css";

export default function DivergenciasCelular() {
  const s = useDivergenciasFiscais();
  const r = s.r;
  const semRede = !r && (s.q.isPaused || (s.q.isError && ehErroDeRede(s.q.error)));
  const filtrados = (r?.itens ?? []).filter((d) => (s.gravidade === "todas" ? true : s.gravidade === "bloqueante" ? d.gravidade === "bloqueante" : d.gravidade !== "bloqueante"));

  return (
    <div className="f15b">
      <Tela
        nome="fiscal-divergencias"
        topo={<Topo titulo="Divergências do cadastro fiscal" subtitulo="Conferências do SPED antes da geração" />}
      >
        <ErroApoio consultas={[[s.lojas, OQUE.lojas]]} />
        <p className="f15b-mudo">As conferências do SPED na geração do arquivo, exibidas antecipadamente. A correção dos cadastros resolve as pendências.</p>

        <section className="cel-cartao f15b-cartao" data-testid="divergencias">
          <div className="f15b-par f15b-par-mes">
            <Field label="Competência">
              <Input type="month" value={s.mes} onChange={(e) => e.target.value && s.setMes(e.target.value)} data-testid="dv-mes" />
            </Field>
            <Field label="Loja">
              <Select
                value={s.loja}
                onChange={(e) => s.setLoja(e.target.value)}
                options={[{ value: "", label: "Todas as lojas" }, ...(s.lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
                data-testid="dv-loja"
              />
            </Field>
          </div>
          <div className="f15b-acoes">
            <Button type="button" className="cel-bt" onClick={() => void s.csv()} carregando={s.baixando} disabled={!r || r.itens.length === 0} data-testid="dv-csv">
              <DownloadSimple size={16} aria-hidden="true" />
              Baixar CSV
            </Button>
          </div>
        </section>

        {semRede ? (
          <EstadoSemConexao15B aoTentar={() => void s.q.refetch()} />
        ) : s.q.isPending ? (
          <EsqueletoLista />
        ) : s.q.error || !r ? (
          <div className="f15b-erro" role="alert">{msgErroLeitura(s.q.error, "Não foi possível carregar as divergências.")}</div>
        ) : (
          <>
            <div className="f15b-kpis" data-testid="dv-resumo">
              <div className="f15b-kpi">
                <span>Divergências</span>
                <strong data-testid="dv-total">{r.itens.length}</strong>
              </div>
              <div className="f15b-kpi" data-tom={r.bloqueantes > 0 ? "perigo" : undefined}>
                <span>Bloqueiam o SPED</span>
                <strong data-testid="dv-bloq">{r.bloqueantes}</strong>
              </div>
              <div className="f15b-kpi" data-tom={r.avisos > 0 ? "aviso" : undefined}>
                <span>Avisos</span>
                <strong>{r.avisos}</strong>
              </div>
            </div>

            {r.itens.length > 0 && (
              <div className="f15b-pilulas">
                <Pilulas
                  rotulo="Gravidade das divergências"
                  valor={s.gravidade}
                  aoEscolher={(v) => s.setGravidade(v as "todas" | "bloqueante" | "aviso")}
                  opcoes={[
                    { valor: "todas", rotulo: "Todas", quantidade: r.itens.length },
                    { valor: "bloqueante", rotulo: "Bloqueiam o SPED", quantidade: r.bloqueantes },
                    { valor: "aviso", rotulo: "Avisos", quantidade: r.avisos },
                  ]}
                />
              </div>
            )}

            {r.itens.length === 0 ? (
              <div className="f15b-aviso" data-tom="sucesso">
                <div className="f15b-aviso-topo">
                  <CheckCircle aria-hidden="true" weight="fill" />
                  <span>Nenhuma divergência no cadastro fiscal deste mês.</span>
                </div>
              </div>
            ) : filtrados.length === 0 ? (
              <p className="f15b-mudo">Nenhuma divergência nesta gravidade.</p>
            ) : (
              <ul className="f15b-lista-itens" data-testid="dv-lista">
                {filtrados.map((d, i) => (
                  <li key={`${d.codigo}-${d.referencia}-${i}`} className="f15b-item">
                    <div className="f15b-item-topo">
                      <b>{d.referencia || d.loja || rotuloOnde[d.onde]}</b>
                      <span className="cel-situacao" data-tom={d.gravidade === "bloqueante" ? "perigo" : "aviso"}>
                        {d.gravidade === "bloqueante" ? "Bloqueia o SPED" : "Aviso"}
                      </span>
                    </div>
                    <small>{d.texto}{d.loja && (s.lojas.data?.length ?? 0) > 1 ? ` · ${d.loja}` : ""}</small>
                    <div className="f15b-acoes">
                      <Link to={ROTA_CORRIGIR_DIVERGENCIA[d.onde] ?? "/fiscal/nfe"} className="btn cel-bt" data-testid="dv-corrigir">
                        Corrigir em {rotuloOnde[d.onde] ?? d.onde}
                      </Link>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </Tela>
    </div>
  );
}
