// REG-05: a central de registros no celular (moldes CEL-02): busca, folha de filtros, lista e o registro em tela inteira.
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { fmtDataHora } from "../../lib/datas";
import { useVoltarOu } from "../../lib/voltar";
import { Ficha } from "../../ui/celular/Ficha";
import { FolhaDeFiltros } from "../../ui/celular/Folha";
import { Linha } from "../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, TotalDaLista } from "../../ui/celular/ListaCelular";
import { Pilulas } from "../../ui/celular/Pilulas";
import { Tela } from "../../ui/celular/Tela";
import { Topo } from "../../ui/celular/Topo";
import { Field, Input, Select } from "../../ui/ui";
import { AvisoDeFalhas, SemRegistros } from "./Avisos";
import { AREAS, FILTROS_PADRAO, filtrosNaFolha, GRAVIDADES, nomeGravidade, PERIODOS, quemFez, rotuloPeriodo, TIPOS, useCampoDeBusca, useDetalhe, type Filtros, type Registros } from "./dados";
import { ConteudoDoRegistro } from "./Detalhe";
import { Paginas } from "./Mesa";

export default function Celular({ r }: { r: Registros }) {
  const voltar = useVoltarOu("/configuracoes");
  const [filtrando, setFiltrando] = useState(false);
  const aberto = useDetalhe(r.registro, r.podeDetalhe, r.itens);
  const [busca, setBusca] = useCampoDeBusca(r.filtros.q, (q) => r.filtrar({ q }));

  if (r.registro)
    return (
      <div className="registros">
        <Ficha nome={`registro:${r.registro}`} titulo="Detalhes do registro" aoVoltar={r.fechar}>
          <ConteudoDoRegistro aberto={aberto} podeDetalhe={r.podeDetalhe} />
        </Ficha>
      </div>
    );

  return (
    <div className="registros">
      <Tela nome="registros" topo={<Topo titulo="Central de registros" aoVoltar={voltar} />}>
        <BuscaCelular rotulo="Código da operação ou nome da ação" valor={busca} aoMudar={(q) => setBusca(q.slice(0, 100))} aoFiltrar={() => setFiltrando(true)} filtrosAtivos={filtrosNaFolha(r.filtros)} />
        <TotalDaLista rotulo={`Período: ${rotuloPeriodo(r.filtros)}`} valor={r.textoTotal} />
        {r.avisoPeriodo ? (
          <p className="reg-alerta" role="status">{r.avisoPeriodo}</p>
        ) : (
          <>
            {r.respondeu && <AvisoDeFalhas r={r} />}
            <div aria-busy={r.lista.isPlaceholderData}>
              <ListaCelular
                consulta={r.lista}
                oque="os registros"
                rotulo="Registros"
                itens={r.itens}
                chave={(i) => `${i.fonte}:${i.id}`}
                linha={(i) => (
                  <Linha
                    key={`${i.fonte}:${i.id}`}
                    titulo={i.rotulo}
                    secundaria={`${fmtDataHora(i.quando)} · ${quemFez(i)} · ${i.area_nome}`}
                    situacao={{ texto: nomeGravidade(i.gravidade), tom: i.gravidade === "erro" ? "perigo" : i.gravidade === "aviso" ? "aviso" : "neutro" }}
                    aoTocar={() => r.abrir(i)}
                    seta
                    testid="registro-linha"
                  />
                )}
                vazio={<SemRegistros r={r} />}
              />
            </div>
            {r.respondeu && <Paginas r={r} />}
          </>
        )}
        {r.podeLogs && <Link className="btn reg-alvo reg-logs" to="/relatorios/$grupo" params={{ grupo: "logs" }}>Exportar em Logs do sistema</Link>}
      </Tela>
      {filtrando && <Filtrar r={r} fechar={() => setFiltrando(false)} />}
    </div>
  );
}

function Filtrar({ r, fechar }: { r: Registros; fechar: () => void }) {
  const [f, setF] = useState<Filtros>(r.filtros);
  const mudar = (parte: Partial<Filtros>) => setF((a) => ({ ...a, ...parte }));
  return (
    <FolhaDeFiltros
      aberta
      onFechar={fechar}
      onLimpar={() => setF({ ...FILTROS_PADRAO, q: f.q })}
      onAplicar={() => {
        r.filtrar(f);
        fechar();
      }}
      testid="registros-filtros"
    >
      <div className="reg-folha">
        <div>
          <span className="reg-rotulo" aria-hidden="true">Período</span>
          <Pilulas rotulo="Período" opcoes={PERIODOS} valor={f.periodo} aoEscolher={(periodo) => mudar({ periodo, de: "", ate: "" })} />
        </div>
        {f.periodo === "intervalo" && (
          <>
            <Field label="Data inicial">
              <Input type="date" value={f.de} onChange={(e) => mudar({ de: e.target.value })} />
            </Field>
            <Field label="Data final">
              <Input type="date" value={f.ate} onChange={(e) => mudar({ ate: e.target.value })} />
            </Field>
          </>
        )}
        <Field label="Área">
          <Select value={f.area} onChange={(e) => mudar({ area: e.target.value })} placeholder="Todas" options={AREAS} />
        </Field>
        <div>
          <span className="reg-rotulo" aria-hidden="true">Tipo</span>
          <Pilulas rotulo="Tipo" opcoes={TIPOS.map((t) => ({ valor: t.value, rotulo: t.label }))} valor={f.tipo || null} aoEscolher={(v) => mudar({ tipo: v === f.tipo ? "" : v })} />
        </div>
        <div>
          <span className="reg-rotulo" aria-hidden="true">Resultado</span>
          <Pilulas rotulo="Resultado" opcoes={GRAVIDADES.map((t) => ({ valor: t.value, rotulo: t.label }))} valor={f.gravidade || null} aoEscolher={(v) => mudar({ gravidade: v === f.gravidade ? "" : v })} />
        </div>
      </div>
    </FolhaDeFiltros>
  );
}
