import { type Schemas } from "@nitrous/api-client";
import { DownloadSimple, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { salvarCsv } from "../../lib/csv";
import { brl, contagem, dataBR } from "../../lib/format";
import { useCan } from "../../lib/session";
import { inteiro, qtd } from "../../lib/numeros";
import { LinhaProduto } from "../../ui/LinhaProduto";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { useExportarCsv } from "../../ui/useExportarCsv";

export type Previa = Schemas["PreviaGC"];
type Contas = NonNullable<Previa["contas"]>;
type LojaGC = { id: string; nome: string };

const FAIXAS: Record<Contas["resumo"][number]["faixas"][number]["faixa"], string> = {
  a_vencer: "A vencer",
  ate_30: "Vencidas até 30 dias",
  de_31_a_90: "Vencidas de 31 a 90 dias",
  de_91_a_365: "Vencidas de 91 dias a 1 ano",
  mais_de_1_ano: "Vencidas há mais de 1 ano",
};
const ONDE: Record<Previa["impedimentos"][number]["onde"], string> = {
  contas: "Abrir contas bancárias",
  formas: "Abrir formas de pagamento",
  plano: "Abrir plano de contas",
  extras: "Abrir campos extras",
};
const LADOS = { contas_receber: "Contas a receber", contas_pagar: "Contas a pagar" } as const;

/** O que a prévia mostra antes de migrar: avisos, o resumo por tipo, as contas por idade e a lista de dados para conferir. */
export function PreviaMigracaoAPI({ previa, lojas, pagas, onPaga }: { previa: Previa; lojas: LojaGC[]; /** vencidas desmarcadas (ids do GestãoClick) */ pagas: Set<string>; onPaga: (ids: string[], paga: boolean) => void }) {
  return (
    <div className="gc-previa" data-testid="gc-previa-resultado">
      {previa.impedimentos.length > 0 && <Impedimentos itens={previa.impedimentos} />}
      {previa.avisos.map((a) => (
        <p key={a} className="gc-aviso">
          <Warning className="ic" /> {a}
        </p>
      ))}
      {previa.lojas_sem_mapa.length > 0 && (
        <p className="gc-aviso">
          <Warning className="ic" /> Lojas que não serão migradas (sem vínculo no Nitrous): {previa.lojas_sem_mapa.map((l) => l.nome).join(", ")}.
        </p>
      )}
      <div className="table-wrap">
        <TabelaResponsiva rotulo="Resumo por tipo" semEnvoltorioDesktop>
          <table>
            <thead>
              <tr>
                <th>Tipo de registro</th>
                <th className="num">Total no GestãoClick</th>
                <th className="num">Já migrados</th>
                <th className="num">A criar (amostra)</th>
                <th className="num">A atualizar</th>
                <th className="num">Pendentes de cadastro</th>
                <th className="num">Registros com erro</th>
              </tr>
            </thead>
            <tbody>
              {previa.recursos.map((r) => (
                <tr key={r.recurso}>
                  <td>
                    {r.titulo}
                    {r.erros.slice(0, 3).map((e, i) => (
                      <small key={i} className="gc-erro gc-bloco">
                        {e.ref ? `${e.ref}: ` : ""}
                        {e.mensagem}
                      </small>
                    ))}
                  </td>
                  <td className="num">{inteiro(r.total)}</td>
                  <td className="num">{inteiro(r.ja_migrados)}</td>
                  <td className="num">
                    {inteiro(r.criar)} <span className="muted">de {inteiro(r.amostra)}</span>
                  </td>
                  <td className="num">{inteiro(r.atualizar)}</td>
                  <td className="num">{inteiro(r.aguardam)}</td>
                  <td className="num">{inteiro(r.com_erro)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      </div>
      {previa.contas && <ContasPorIdade contas={previa.contas} pagas={pagas} onPaga={onPaga} />}
      {(previa.estoque_ignorado ?? []).length > 0 && <SaldosIgnorados itens={previa.estoque_ignorado ?? []} />}
      {previa.problemas.length > 0 && <Problemas problemas={previa.problemas} lojas={lojas} />}
    </div>
  );
}

/** Saldos que a migração não lança: o produto já teve movimento no Nitrous naquela loja (conta-se à mão depois). */
function SaldosIgnorados({ itens }: { itens: NonNullable<Previa["estoque_ignorado"]> }) {
  return (
    <section className="gc-saldos-ignorados" aria-labelledby="gc-ignorados-titulo" data-testid="gc-estoque-ignorado">
      <h3 id="gc-ignorados-titulo">{contagem(itens.length, "saldo de estoque que não será importado", "saldos de estoque que não serão importados")}</h3>
      <p className="muted">Produto que já teve movimentação na loja mantém o saldo do Nitrous. Confira por contagem.</p>
      <ul className="lp-lista gc-lista">
        {itens.map((i) => (
          <LinhaProduto key={i.item_id + i.loja_nome} foto={i.foto_id} nome={i.ref} secundaria={[i.codigo && `Código ${i.codigo}`, i.loja_nome].filter(Boolean).join(" · ")} colunas={[{ titulo: "Quantidade", valor: qtd(i.quantidade) }]} />
        ))}
      </ul>
    </section>
  );
}

/** O que falta no Nitrous: enquanto houver, a migração das contas em aberto não começa. */
function Impedimentos({ itens }: { itens: Previa["impedimentos"] }) {
  const podeAbrir = useCan()("financeiro.auxiliares.ver");
  return (
    <section className="gc-impedimentos" aria-labelledby="gc-impedimentos-titulo" data-testid="gc-impedimentos">
      <h3 id="gc-impedimentos-titulo">Cadastros pendentes para as contas em aberto</h3>
      <ul>
        {itens.map((i) => (
          <li key={i.mensagem}>
            <Warning className="ic" aria-hidden="true" />
            <div>
              <p>{i.mensagem}</p>
              {podeAbrir && (
                <Link to="/financeiro/auxiliares" search={{ aba: i.onde } as never} className="btn">
                  {ONDE[i.onde]}
                </Link>
              )}
            </div>
          </li>
        ))}
      </ul>
      <p className="muted">
        {podeAbrir ? "A lista é atualizada ao voltar a esta tela." : "Solicite o ajuste ao administrador. A lista é atualizada ao voltar a esta tela."}
      </p>
    </section>
  );
}

function ContasPorIdade({ contas, pagas, onPaga }: { contas: Contas; pagas: Set<string>; onPaga: (ids: string[], paga: boolean) => void }) {
  const semPar = [
    { titulo: "Formas de pagamento sem correspondência no Nitrous", nomes: contas.formas_sem_par },
    { titulo: "Contas do plano de contas sem correspondência no Nitrous", nomes: contas.planos_sem_par },
  ].filter((x) => x.nomes.length > 0);
  return (
    <section className="gc-contas" aria-labelledby="gc-contas-titulo" data-testid="gc-contas">
      <h3 id="gc-contas-titulo">Contas em aberto por faixa de vencimento</h3>
      <p className="muted">São lançadas em aberto as contas a vencer e as vencidas a partir de {dataBR(contas.desde)}. As anteriores ficam somente no histórico, para consulta.</p>
      {contas.resumo.length === 0 && <p className="muted">Nenhuma conta em aberto no GestãoClick.</p>}
      <div className="gc-contas-lojas">
        {contas.resumo.map((r) => (
          <div key={r.recurso + r.loja_gc} className="gc-contas-loja">
            <h4>
              {LADOS[r.recurso]} · {r.loja_nome || r.loja_gc}
            </h4>
            <dl className="gc-faixas">
              {r.faixas.map((f) => (
                <div key={f.faixa}>
                  <dt>{FAIXAS[f.faixa]}</dt>
                  <dd>
                    {inteiro(f.quantidade)} <span className="muted">· {brl(f.valor)}</span>
                  </dd>
                </div>
              ))}
            </dl>
            <p className="gc-contas-total">
              <b>
                {contagem(r.entram, "conta a lançar em aberto", "contas a lançar em aberto")} ({brl(r.valor_entram)})
              </b>
              <span className="muted">
                {inteiro(r.so_historico)} somente para consulta ({brl(r.valor_historico)})
              </span>
            </p>
          </div>
        ))}
      </div>
      {(["contas_receber", "contas_pagar"] as const).map((lado) => {
        const lista = contas.revisao.filter((x) => x.recurso === lado);
        if (lista.length === 0) return null;
        const marcadas = lista.filter((x) => pagas.has(x.externo_id)).length;
        return (
          <details key={lado} className="gc-revisao" data-testid={`gc-revisao-${lado}`}>
            <summary>
              <span>
                {LADOS[lado]}: revisar {contagem(lista.length, "vencida a importar", "vencidas a importar")}
              </span>
              {marcadas > 0 && <small className="muted">{contagem(marcadas, "marcada como já paga", "marcadas como já pagas")}</small>}
            </summary>
            <p className="muted">Desmarque as contas já pagas: elas ficam somente no histórico e não são lançadas em migrações futuras.</p>
            <div className="gc-acoes">
              <button type="button" className="btn ghost" onClick={() => onPaga(lista.map((x) => x.externo_id), true)}>
                Desmarcar todas
              </button>
              <button type="button" className="btn ghost" onClick={() => onPaga(lista.map((x) => x.externo_id), false)}>
                Marcar todas
              </button>
            </div>
            <ul>
              {lista.map((x) => (
                <li key={x.externo_id}>
                  <label className="gc-conta">
                    <input type="checkbox" checked={!pagas.has(x.externo_id)} onChange={(e) => onPaga([x.externo_id], !e.target.checked)} />
                    <span className="gc-conta-texto">
                      {x.pessoa || "Cliente ou fornecedor não informado"}
                      <small className="muted">
                        {x.ref} · vencimento {dataBR(x.vencimento)} ({contagem(x.dias_atraso, "dia", "dias")} em atraso)
                      </small>
                    </span>
                    <span className="gc-conta-valor">{brl(x.valor)}</span>
                  </label>
                </li>
              ))}
            </ul>
          </details>
        );
      })}
      {semPar.map((s) => (
        <p key={s.titulo} className="gc-aviso">
          <Warning className="ic" />
          <span>
            {s.titulo} (é usado o padrão da loja, e o nome original fica na observação): {s.nomes.join(", ")}.
          </span>
        </p>
      ))}
    </section>
  );
}

function Problemas({ problemas, lojas }: { problemas: Previa["problemas"]; lojas: LojaGC[] }) {
  const nomeLoja = (id: string) => lojas.find((l) => l.id === id)?.nome ?? id;
  const resumo = new Map<string, number>();
  for (const p of problemas) resumo.set(p.titulo, (resumo.get(p.titulo) ?? 0) + 1);
  const { exportar, exportando } = useExportarCsv(async () => {
    salvarCsv(
      [["Problema", "Loja no GestãoClick", "id no GestãoClick", "Registro", "Detalhe"], ...problemas.map((p) => [p.titulo, p.loja_gc ? nomeLoja(p.loja_gc) : "", p.externo_id, p.ref, p.detalhe])],
      "dados-para-conferir-gestaoclick.csv",
    );
  }, "Não foi possível baixar a lista.");
  return (
    <section className="gc-problemas" aria-labelledby="gc-problemas-titulo" data-testid="gc-problemas">
      <h3 id="gc-problemas-titulo">{contagem(problemas.length, "dado para conferir", "dados para conferir")}</h3>
      <p className="muted">Não impedem a migração. Recomenda-se corrigir no GestãoClick ou, após a importação, no cadastro do Nitrous.</p>
      <ul>
        {[...resumo].map(([titulo, n]) => (
          <li key={titulo}>
            {titulo}: <b>{inteiro(n)}</b>
          </li>
        ))}
      </ul>
      <button type="button" className="btn" onClick={exportar} disabled={exportando} data-testid="gc-problemas-baixar">
        <DownloadSimple className="ic" /> Baixar dados para conferência (CSV)
      </button>
    </section>
  );
}
