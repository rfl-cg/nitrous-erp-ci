// REG-05: a central de registros no computador e no tablet: filtros, tabela e a gaveta do registro.
import { X } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { fmtDataHoraAno2 } from "../../lib/datas";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { Drawer, Field, Input, Select, Spinner } from "../../ui/ui";
import { AvisoDeFalhas, SemRegistros } from "./Avisos";
import { AREAS, filtrosAlterados, GRAVIDADES, nomeGravidade, PERIODOS, quemFez, TIPOS, useCampoDeBusca, useDetalhe, type PeriodoValor, type Registros } from "./dados";
import { ConteudoDoRegistro } from "./Detalhe";

const COLUNAS: ColunaResponsiva[] = [
  { id: "quando", label: "Data e hora", prioridade: 1 },
  { id: "o-que", label: "O que aconteceu", prioridade: 1, principal: true },
  { id: "area", label: "Área", prioridade: 2 },
  { id: "quem", label: "Pessoa ou agente", prioridade: 2 },
  { id: "resultado", label: "Resultado", prioridade: 1 },
];

export function Mesa({ r }: { r: Registros }) {
  const f = r.filtros;
  const aberto = useDetalhe(r.registro, r.podeDetalhe, r.itens);
  const [busca, setBusca] = useCampoDeBusca(f.q, (q) => r.filtrar({ q }));
  // a lista vazia da primeira página já oferece «Limpar filtros»: a barra não repete o botão
  const vazia = r.respondeu && !r.falhou && !r.avisoPeriodo && r.pagina === 1 && r.itens.length === 0;

  return (
    <div className="registros">
      <div className="page-head">
        <h1>Central de registros</h1>
        {r.podeLogs && <Link className="btn reg-alvo" to="/relatorios/$grupo" params={{ grupo: "logs" }}>Exportar em Logs do sistema</Link>}
      </div>

      <div className="reg-filtros" role="search" aria-label="Filtros dos registros">
        <Field label="Período">
          <Select value={f.periodo} onChange={(e) => r.filtrar({ periodo: e.target.value as PeriodoValor, de: "", ate: "" })} options={PERIODOS.map((p) => ({ value: p.valor, label: p.rotulo }))} />
        </Field>
        {f.periodo === "intervalo" && (
          <>
            <Field label="Data inicial">
              <Input type="date" value={f.de} onChange={(e) => r.filtrar({ de: e.target.value })} />
            </Field>
            <Field label="Data final">
              <Input type="date" value={f.ate} onChange={(e) => r.filtrar({ ate: e.target.value })} />
            </Field>
          </>
        )}
        <Field label="Área">
          <Select value={f.area} onChange={(e) => r.filtrar({ area: e.target.value })} placeholder="Todas" options={AREAS} />
        </Field>
        <Field label="Tipo">
          <Select value={f.tipo} onChange={(e) => r.filtrar({ tipo: e.target.value })} placeholder="Todos" options={TIPOS} />
        </Field>
        <Field label="Resultado">
          <Select value={f.gravidade} onChange={(e) => r.filtrar({ gravidade: e.target.value })} placeholder="Todos" options={GRAVIDADES} />
        </Field>
        <Field label="Código da operação ou nome da ação" className="reg-busca">
          <Input type="search" maxLength={100} autoComplete="off" value={busca} onChange={(e) => setBusca(e.target.value)} />
        </Field>
        {filtrosAlterados(f) && !vazia && <button type="button" className="btn reg-alvo reg-limpar" onClick={r.limpar}>Limpar filtros</button>}
      </div>

      {r.avisoPeriodo ? (
        <p className="reg-alerta" role="status">{r.avisoPeriodo}</p>
      ) : r.falhou ? (
        <ErroCarregar q={r.lista} oque="os registros" />
      ) : !r.respondeu ? (
        <Spinner />
      ) : (
        <div aria-busy={r.lista.isPlaceholderData}>
          <AvisoDeFalhas r={r} />
          {r.itens.length === 0 ? (
            <SemRegistros r={r} />
          ) : (
            <>
              <p className="reg-total" role="status">{r.textoTotal}</p>
              <TabelaResponsiva rotulo="Central de registros" className="table-wrap" colunas={COLUNAS} paginada>
                <table>
                  <thead>
                    <tr>{COLUNAS.map((c) => <th key={c.id}>{c.label}</th>)}</tr>
                  </thead>
                  <tbody>
                    {r.itens.map((i) => (
                      <tr key={`${i.fonte}:${i.id}`} className="reg-linha" data-testid="registro-linha" {...linhaClicavel(() => r.abrir(i))}>
                        <td className="reg-quando">{fmtDataHoraAno2(i.quando)}</td>
                        <td><b>{i.rotulo}</b></td>
                        <td>{i.area_nome}</td>
                        <td>{quemFez(i)}</td>
                        <td><span className="reg-gravidade" data-gravidade={i.gravidade}>{nomeGravidade(i.gravidade)}</span></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
            </>
          )}
          <Paginas r={r} />
        </div>
      )}

      <Drawer open={!!r.registro} onClose={r.fechar} label="Detalhes do registro">
        {r.registro && (
          <>
            <header className="drawer-head">
              <div className="row1">
                <h2>Detalhes do registro</h2>
                <div className="tools"><button type="button" className="icon-btn" onClick={r.fechar} aria-label="Fechar"><X className="ic" /></button></div>
              </div>
            </header>
            <div className="drawer-body">
              <ConteudoDoRegistro aberto={aberto} podeDetalhe={r.podeDetalhe} />
            </div>
          </>
        )}
      </Drawer>
    </div>
  );
}

export function Paginas({ r }: { r: Registros }) {
  if (r.pagina === 1 && !r.temProxima) return null;
  const ocupado = r.lista.isFetching;
  return (
    <nav className="reg-paginas" aria-label="Páginas">
      <button type="button" className="btn reg-alvo" disabled={ocupado || r.pagina <= 1} onClick={() => r.irPagina(r.pagina - 1)}>Anterior</button>
      <span>Página {r.pagina}</span>
      <button type="button" className="btn reg-alvo" disabled={ocupado || !r.temProxima} onClick={() => r.irPagina(r.pagina + 1)}>Próxima</button>
    </nav>
  );
}
