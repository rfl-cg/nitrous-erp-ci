// CEL-09B: reajuste de preços no celular (desenho reajuste.webp). Os campos, a prévia e a gravação são os do computador
// (`useReajuste`); aqui o arranjo, a lista em linha de produto e a confirmação dita com a tabela e as lojas.
import { DownloadSimple, Funnel, WarningCircle } from "@phosphor-icons/react";
import { useRef, type ReactNode } from "react";
import { contagem, plural } from "../../../lib/format";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { RodapePaginacao } from "../../../ui/Paginacao";
import { RodapeTarefa, type AcaoPrincipal } from "../../../ui/celular/Barra";
import { levarAoCampo } from "../../../ui/celular/falta";
import { Folha, FolhaDeAcoes } from "../../../ui/celular/Folha";
import { Button, Empty, Field, Input, Spinner } from "../../../ui/ui";
import { nomeGrupo } from "../comum";
import { CamposProdutos, CamposRegra, num, pct, POR_PAGINA, Pulados, situacaoDaLinha, useReajuste, type Reajuste } from "../ReajustePrecos";
import TelaItensCel from "./TelaItensCel";

/**
 * As lojas de uma tabela, ditas só pelo que a tabela lista: a lista de lojas do usuário é a das que ele alcança (e chega depois),
 * então não serve para afirmar «todas as lojas».
 */
function lojasDaTabela(ids: string[], conhecidas: { id: string; nome: string }[]) {
  if (!ids.length) return "";
  const nomes = ids.map((id) => conhecidas.find((l) => l.id === id)?.nome);
  if (ids.length > 3 || nomes.some((n) => !n)) return `de ${contagem(ids.length, "loja", "lojas")}`;
  return ids.length === 1 ? `da loja ${nomes[0]}` : `das lojas ${nomes.join(", ")}`;
}

/** A tabela e as lojas em que o preço muda; só custo não tem tabela. */
function ondeMuda(st: Reajuste) {
  if (!st.corpo?.regra.campos.includes("preco")) return " no custo";
  const tabela = st.tabelas.data?.find((t) => (st.corpo?.regra.tabela_id ? t.id === st.corpo.regra.tabela_id : t.padrao));
  if (!tabela) return " no preço de venda";
  const lojas = lojasDaTabela(tabela.lojas, st.lojas.data ?? []);
  return `${st.corpo.regra.campos.includes("custo") ? " no custo e" : ""} na tabela ${tabela.nome}${lojas && `, ${lojas}`}`;
}

export default function ReajusteCelular({ abas, irHistorico }: { abas: ReactNode; irHistorico: () => void }) {
  const st = useReajuste();
  const { f, corpo, p, previa, verPrevia, aplicar, podeAplicar, aplicando, confirmou, erro, resultado, grupos, node } = st;
  const [filtros, setFiltros] = useEstadoDaTela("reaj-folha-filtros", false);
  const [mais, setMais] = useEstadoDaTela("reaj-folha-mais", false);
  const confirma = useRef<HTMLLabelElement>(null);
  const grupo = grupos.data?.find((g) => g.id === f.grupo_id);
  // a prévia à vista é a do que está digitado; mudou o filtro ou a regra, o rodapé volta a «Ver prévia»
  const pedida = !!corpo && JSON.stringify(st.montar()) === JSON.stringify(corpo);
  const emDia = pedida && !!p && !previa.isPlaceholderData;
  // enquanto calcula o que já foi pedido (inclusive a página seguinte), tocar de novo voltaria à página 1
  const calculando = pedida && previa.isFetching;
  const outrosFiltros = [f.fornecedor_id, f.marca.trim(), f.modelo.trim(), f.q.trim(), f.compra, f.loja_id, f.situacao, !f.ativos].filter(Boolean).length;

  const acao: AcaoPrincipal = !emDia
    ? { rotulo: calculando ? "Calculando…" : "Ver prévia", aoTocar: verPrevia, desabilitado: calculando, testid: "reajuste-ver-previa" }
    : {
        rotulo: p.afetados ? `Aplicar em ${contagem(p.afetados, "produto", "produtos")}` : "Nenhum produto a alterar",
        aoTocar: () => aplicar(ondeMuda(st), true),
        carregando: aplicando,
        rotuloCarregando: "Aplicando…",
        desabilitado: !podeAplicar && !(p.exige_confirmacao && !confirmou && !p.excedeu_limite),
        falta: p.exige_confirmacao && !confirmou && !p.excedeu_limite && p.afetados > 0 ? { texto: "Confirme a revisão da prévia", ir: () => levarAoCampo(confirma.current) } : null,
        testid: "reajuste-aplicar",
      };

  return (
    <TelaItensCel
      nome="reajuste-precos"
      testid="reajuste-novo"
      titulo="Reajuste de preços"
      subtitulo={[grupo ? nomeGrupo(grupo) : "Todos os grupos", outrosFiltros ? contagem(outrosFiltros, "outro filtro", "outros filtros") : "", p ? contagem(p.afetados, "produto", "produtos") : ""].filter(Boolean).join(" · ")}
      aoTocarSubtitulo={() => setFiltros(true)}
      acoes={[
        { rotulo: "Filtrar produtos", icone: Funnel, abre: "dialog", aoTocar: () => setFiltros(true) },
        emDia ? { rotulo: "Exportar a prévia", icone: DownloadSimple, abre: "dialog", aoTocar: () => setMais(true) } : undefined,
      ]}
      abas={abas}
      rodape={<RodapeTarefa acao={acao} />}
    >
      <div className="reaj pr-bloco">
        <CamposRegra st={st} />
        {erro && <p className="err" role="alert">{erro}</p>}
      </div>

      {resultado && (
        <div className="reaj pr-bloco" data-testid="reajuste-resultado" role="status">
          <h2>Reajuste aplicado</h2>
          <p>
            {contagem(resultado.aplicados, "produto reajustado", "produtos reajustados")}.{resultado.pulados.length ? ` ${contagem(resultado.pulados.length, "ficou como estava", "ficaram como estavam")}.` : ""}
          </p>
          {resultado.pulados.length > 0 && <Pulados lista={resultado.pulados} />}
          <Button type="button" className="cel-bt largo" onClick={irHistorico}>Ver no histórico (desfazer)</Button>
        </div>
      )}

      {corpo && (
        <section className="reaj pr-secao" data-testid="reajuste-previa">
          <h2>Simulação de preços</h2>
          {p ? (
            <p className="pr-resumo">
              <b data-testid="reajuste-afetados">{p.afetados}</b> {plural(p.afetados, "produto muda", "produtos mudam")}
              {p.pulados > 0 ? ` · ${contagem(p.pulados, "permanece sem alteração", "permanecem sem alteração")}` : ""}
              {p.tabela_nome ? ` · tabela ${p.tabela_nome}` : ""}.
            </p>
          ) : null}
          {previa.isFetching && !p && <Spinner />}
          {!previa.isFetching && estadoDaLista(previa, false) === "erro" && <ErroCarregar q={previa} oque="a prévia" />}
          {p && (
            <>
              {p.margem_negativa > 0 && (
                <p className="reaj-aviso" role="status">
                  <WarningCircle className="ic" /> {contagem(p.margem_negativa, "produto ficaria", "produtos ficariam")} vendendo abaixo do custo.
                </p>
              )}
              {p.excedeu_limite && (
                <p className="reaj-aviso erro" role="alert">
                  <WarningCircle className="ic" /> O filtro encontrou mais de {p.limite} produtos. Refine o filtro (grupo, fornecedor, marca) e reajuste por partes.
                </p>
              )}
              {p.pode_ver_custo && p.linhas.length > 0 && <p className="pr-resumo">Markup = acréscimo sobre o custo (preço ÷ custo − 1), não a margem sobre a venda.</p>}
              {p.linhas.length === 0 ? (
                <Empty title="Nenhum produto neste filtro" text="Altere o grupo, o fornecedor ou a busca." />
              ) : (
                <ul className="lp-lista cel-cartao pr-lista" aria-label="Prévia do reajuste">
                  {p.linhas.map((l) => (
                    <LinhaProduto
                      key={l.item_id}
                      data-testid="reajuste-linha"
                      foto={l.foto_id}
                      nome={l.nome}
                      secundaria={l.codigo}
                      colunas={[
                        { titulo: "Preço atual", valor: num(l.preco_atual) },
                        { titulo: "Variação", valor: pct(l.preco_variacao_pct) },
                        p.pode_ver_custo && { titulo: "Custo", valor: l.custo_atual ? (l.custo_novo ? `${num(l.custo_atual)} → ${num(l.custo_novo)}` : num(l.custo_atual)) : "Sem custo" },
                        p.pode_ver_custo && { titulo: "Markup", valor: l.margem_atual_pct ? `${num(l.margem_atual_pct)}% → ${num(l.margem_nova_pct)}%` : "—" },
                        { titulo: "Novo preço", valor: num(l.preco_novo) },
                      ]}
                    >
                      <p className="pr-situacao">{situacaoDaLinha(l)}</p>
                    </LinhaProduto>
                  ))}
                </ul>
              )}
              <RodapePaginacao pagina={st.pagina} total={p.total} tamanho={POR_PAGINA} paginar={st.setPagina} texto={<>{p.total} produtos no filtro · página {st.pagina}</>} esconder="tudo" />
              <div className="pr-bloco">
                <Field label="Nome no histórico (opcional)" hint="Ex.: Fornecedor X, +8%">
                  <Input value={st.descricao} onChange={(e) => st.setDescricao(e.target.value)} maxLength={200} />
                </Field>
                {p.exige_confirmacao && (
                  <label className="reaj-confirma" ref={confirma}>
                    <input type="checkbox" checked={confirmou} onChange={(e) => st.setConfirmou(e.target.checked)} data-testid="reajuste-confirmar-grande" />
                    <span>
                      <b>Reajuste grande.</b> {p.motivo_confirmacao} Confirmo a revisão da prévia.
                    </span>
                  </label>
                )}
              </div>
            </>
          )}
        </section>
      )}

      <Folha aberta={filtros} titulo="Produtos do reajuste" onFechar={() => setFiltros(false)} rodape={<Button type="button" className="cel-bt primary alto" onClick={() => setFiltros(false)}>Concluir</Button>}>
        <div className="reaj">
          <p className="pr-resumo">Deixe tudo vazio para reajustar todos os produtos ativos. Produtos com variações ou kits não são incluídos (reajuste pela ficha).</p>
          <CamposProdutos st={st} />
        </div>
      </Folha>
      <FolhaDeAcoes aberta={mais} titulo="Exportar a prévia" onFechar={() => setMais(false)} acoes={[{ rotulo: "Excel", icone: DownloadSimple, aoTocar: () => void st.exportar("xlsx") }, { rotulo: "CSV", icone: DownloadSimple, aoTocar: () => void st.exportar("csv") }]} />
      {node}
    </TelaItensCel>
  );
}
