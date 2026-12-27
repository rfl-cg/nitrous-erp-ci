// Catálogo do novo pedido no celular (CEL-05): grupos numa coluna fixa, produtos à direita com a quantidade na própria linha,
// variações abertas no lugar e o total com o próximo passo no rodapé. Dados, busca e folha do produto são os do catálogo de
// sempre (`useTelaDoCatalogo`, `Itens`); aqui muda o desenho.
import type { Schemas } from "@nitrous/api-client";
import { CaretDown, Eye, MagnifyingGlass, Plus, Storefront, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { createContext, useContext, useState } from "react";
import { hojeISO } from "../../../lib/datas";
import { brl } from "../../../lib/format";
import { palavrasDe, soSemelhantes, tituloSemelhantes, contemPalavras } from "../../../lib/trechos";
import { parseNum } from "../../../lib/numeros";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { FotoProduto } from "../../../ui/FotoProduto";
import { ComMicrofone } from "../../../ui/Microfone";
import { Empty, Sheet, Spinner, useToast } from "../../../ui/ui";
import { saldoVendavel } from "../alternativas-regras";
import { CartaoRotaHoje } from "../CartaoRotaHoje";
import { precoPadrao, subCampo, useCarrinho } from "../carrinho";
import { chaveGrupo, Destaque, Estoque, Itens, useEscopo, useTelaDoCatalogo, type LinhaProps } from "../Catalogo";
import { fotosDosGrupos } from "../catalogo-local";
import { ChipAlternativas } from "../ChipAlternativas";
import { FolhaProduto } from "../FolhaProduto";
import { PrecoProduto } from "../Promo";
import { Stepper } from "../Stepper";
import { contagemDeItens, proximoPasso } from "./proximo";
import "../pedido.css";
import "./pedido-celular.css";

type Item = Schemas["CampoItem"];
type Variacao = Schemas["CampoVariacao"];
type GrupoCampo = Schemas["CampoGrupo"];

type Lista = { aberta: string; alternar: (id: string) => void; verFoto: (i: Item) => void };
const DaLista = createContext<Lista>({ aberta: "", alternar: () => undefined, verFoto: () => undefined });

/** O total do produto no pedido; só as linhas com quantidade leem o pedido. */
function TotalNoPedido({ id }: { id: string }) {
  const c = useCarrinho();
  const total = c.linhas.filter((l) => (l.pai_id ?? l.item_id) === id).reduce((t, l) => t + subCampo(l), 0);
  return (
    <div>
      <dt>Total</dt>
      <dd className="num">{brl(total)}</dd>
    </div>
  );
}

function LinhaVariacao({ i, v, promos }: { i: Item; v: Variacao; promos: LinhaProps["promos"] }) {
  const c = useCarrinho();
  const toast = useToast();
  const nome = `${i.nome} ${v.variacao}`;
  const linha = c.linhas.find((l) => l.item_id === v.item_id && l.variacao === v.variacao);
  const qtd = parseNum(linha?.quantidade) || 0;
  const precos = v.precos.length ? v.precos : i.precos;
  const preco = (precos.find((p) => p.padrao) ?? precos[0])?.valor;
  const somar = () => {
    const { desfazer } = c.adicionar(i, { variacao: v });
    const semSaldo = i.tipo !== "servico" && saldoVendavel(v, hojeISO()) <= 0;
    toast(`Adicionado: ${nome}${semSaldo ? (Number(v.estoque) > 0 ? " · estoque vencido" : " · sem estoque na loja") : ""}`, "ok", { rotulo: "Desfazer", aoTocar: desfazer });
  };
  return (
    <li className="cc-var" data-testid="campo-variacao">
      <b>{v.variacao}</b>
      <div className="cc-nums">
        <dl>
          <div>
            <dt>Preço</dt>
            <dd><PrecoProduto item={{ ...i, variacao_id: v.item_id }} preco={preco} unidade={i.unidade} promos={promos} className="cc-preco num" /></dd>
          </div>
          {i.tipo !== "servico" && (
            <div>
              <dt>Estoque</dt>
              <dd><Estoque i={{ ...i, estoque: v.estoque, validades: v.validades }} /></dd>
            </div>
          )}
          {linha && (
            <div>
              <dt>Total</dt>
              <dd className="num">{brl(subCampo(linha))}</dd>
            </div>
          )}
        </dl>
        {qtd > 0 ? (
          <Stepper nome={nome} valor={qtd} lixeira onMenos={() => c.mudarQtd(v.item_id, v.variacao, qtd - 1)} onMais={() => c.mudarQtd(v.item_id, v.variacao, qtd + 1)} onDigitar={(n) => c.mudarQtd(v.item_id, v.variacao, n)} />
        ) : (
          <button type="button" className="cp-add" aria-label={`Adicionar ${nome}`} disabled={!c.carregado || !preco} onClick={somar}>
            <Plus className="ic" />
          </button>
        )}
      </div>
    </li>
  );
}

function LinhaCatalogo({ i, q, oculto, qtd, carregado, mudarQtd, onAbrir, onAdicionar, onAlternativa, promos }: LinhaProps) {
  const { aberta, alternar, verFoto } = useContext(DaLista);
  const expandida = i.possui_variacoes && aberta === i.id;
  const alternativas = !!onAlternativa && i.tipo !== "servico" && !i.possui_variacoes && !!i.alternativas?.length && saldoVendavel(i, hojeISO()) <= 0;
  return (
    <li className="cc-prod" data-testid="campo-produto" data-item={i.id}>
      <button type="button" className="cc-foto" aria-label={`Ampliar a foto de ${i.nome}`} disabled={!i.foto_id} onClick={() => verFoto(i)}>
        <FotoProduto id={i.foto_id} nome="" />
      </button>
      <div className="cc-tx">
        <button type="button" className="cc-nome" aria-label={`Abrir ${i.nome}`} onClick={() => onAbrir(i)}>
          <b><Destaque texto={i.nome} q={q} />{oculto && <span className="cp-oculto" data-testid="campo-oculto">oculto p/ vendedor</span>}</b>
          <span className="mono"><Destaque texto={i.codigo} q={q} /></span>
        </button>
        <div className="cc-nums">
          <dl>
            <div>
              <dt>Preço</dt>
              <dd><PrecoProduto item={i} preco={precoPadrao(i)} unidade={i.unidade} promos={promos} className="cc-preco num" /></dd>
            </div>
            {i.tipo !== "servico" && (
              <div>
                <dt>Estoque</dt>
                <dd><Estoque i={i} /></dd>
              </div>
            )}
            {qtd > 0 && <TotalNoPedido id={i.id} />}
          </dl>
          {i.possui_variacoes ? (
            <button type="button" className="cc-abre" aria-expanded={expandida} aria-label={`Selecionar variação de ${i.nome}`} onClick={() => alternar(i.id)}>
              {qtd > 0 && <b className="num">{qtd}</b>}
              <CaretDown className="ic" />
            </button>
          ) : qtd > 0 ? (
            <Stepper nome={i.nome} valor={qtd} lixeira onMenos={() => mudarQtd(i.id, "", qtd - 1)} onMais={() => mudarQtd(i.id, "", qtd + 1)} onDigitar={(n) => mudarQtd(i.id, "", n)} />
          ) : (
            <button type="button" className="cp-add" aria-label={`Adicionar ${i.nome}`} disabled={!carregado} onClick={() => onAdicionar(i)}>
              <Plus className="ic" />
            </button>
          )}
        </div>
      </div>
      {expandida && (
        <ul className="cc-vars" aria-label={`Variações de ${i.nome}`}>
          {i.variacoes.map((v) => <LinhaVariacao key={v.item_id} i={i} v={v} promos={promos} />)}
        </ul>
      )}
      {alternativas && <div className="cp-prod-alt"><ChipAlternativas itemId={i.id} quantidade={1} nome={i.nome} onVer={onAlternativa} /></div>}
    </li>
  );
}

/** A coluna de grupos: foto, nome e o que já está no pedido; em ordem alfabética, «Sem grupo» por último. */
function ColunaDeGrupos({ grupos, escolhido, noPedido, onEscolher }: { grupos: GrupoCampo[]; escolhido: string; noPedido: (g: GrupoCampo) => number; onEscolher: (k: string) => void }) {
  const escopo = useEscopo();
  // erro-silencioso: a foto do grupo é enfeite; sem o catálogo do aparelho, sai o ícone de produto
  const fotos = useQuery({ queryKey: ["campo", "catalogo", "fotos-grupos", escopo?.loja_id], enabled: !!escopo, networkMode: "always", queryFn: () => fotosDosGrupos(escopo!) });
  return (
    <nav className="cc-grupos" aria-label="Grupos de produtos">
      {grupos.map((g) => {
        const k = chaveGrupo(g);
        const n = noPedido(g);
        return (
          <button type="button" key={k} className="cc-grupo" aria-pressed={k === escolhido} onClick={() => onEscolher(k)} data-testid="campo-grupo">
            <FotoProduto id={fotos.data?.[k]} nome="" />
            <span className="cc-grupo-nome">{g.nome}</span>
            {n > 0 && <span className="cc-grupo-nop num" data-testid="campo-grupo-pedido">{n}<span className="sr-only"> no pedido</span></span>}
          </button>
        );
      })}
    </nav>
  );
}

const ordemGrupos = (a: GrupoCampo, b: GrupoCampo) => Number(!a.id) - Number(!b.id) || a.nome.localeCompare(b.nome, "pt-BR", { sensitivity: "base" });

export default function CatalogoCelular() {
  const t = useTelaDoCatalogo();
  const { carrinho, texto, setTexto, q, comEstoque, setComEstoque, como, setComo, folha, setFolha, filtros, resumo, semEstoque, visaoCompleta, podeVerComo, adicionar, abrirFolha, abrirAlternativa } = t;
  const nav = useNavigate();
  const [grupoEscolhido, setGrupo] = useState("");
  const [aberta, setAberta] = useState("");
  const [foto, setFoto] = useState<Item | null>(null);
  const grupos = [...t.grupos].sort(ordemGrupos);
  const grupo = grupos.find((g) => chaveGrupo(g) === grupoEscolhido) ?? grupos[0];
  const proximo = proximoPasso(carrinho);
  const gruposAchados = q && palavrasDe(q).length ? grupos.filter((g) => contemPalavras(g.nome, q)).slice(0, 2) : [];
  const lista: Lista = { aberta, alternar: (id) => setAberta((a) => (a === id ? "" : id)), verFoto: setFoto };
  const irAoGrupo = (k: string) => (setTexto(""), setGrupo(k));

  const resultados = (itens: Item[], total: number) => (
    <>
      {soSemelhantes(q, itens) && <p className="cc-aviso" role="status">{tituloSemelhantes(q)}</p>}
      {(gruposAchados.length > 0 || itens.some((i) => i.possui_variacoes)) && (
        <section aria-label="Sugestões" className="cc-sugestoes">
          <h2 className="cc-cab">Sugestões</h2>
          {gruposAchados.map((g) => (
            <button type="button" key={chaveGrupo(g)} className="cc-sug" onClick={() => irAoGrupo(chaveGrupo(g))}>
              <b>{g.nome}</b>
              <small>Grupo com {g.quantidade} {g.quantidade === 1 ? "produto" : "produtos"}</small>
            </button>
          ))}
          {itens.filter((i) => i.possui_variacoes).slice(0, 3).map((i) => (
            <button type="button" key={i.id} className="cc-sug" onClick={() => (irAoGrupo(i.grupo_id || "sem"), setAberta(i.id))}>
              <b>{i.nome}</b>
              <small>{i.variacoes.length} {i.variacoes.length === 1 ? "variação" : "variações"}</small>
            </button>
          ))}
        </section>
      )}
      <h2 className="cc-cab" data-testid="campo-resumo" role="status">Produtos <span>{total} {total === 1 ? "resultado" : "resultados"}</span></h2>
    </>
  );

  return (
    <DaLista.Provider value={lista}>
      <div className="cc cel" data-testid="campo-catalogo">
        <div className="cc-topo">
          {carrinho.parado && (
            <div className="cp-aviso" role="status" data-testid="campo-parado">
              <b>Pedido sem alterações</b>
              <span>O pedido está salvo, mas sem alterações há mais de 8 horas.</span>
              <div className="cp-aviso-ac">
                <button type="button" className="btn primary" onClick={carrinho.retomar}>Continuar este pedido</button>
                <button type="button" className="btn" onClick={carrinho.descartar}>Descartar</button>
              </div>
            </div>
          )}
          <CartaoRotaHoje />
          <label className="cp-busca">
            <MagnifyingGlass className="ic" />
            <ComMicrofone aoTexto={setTexto}>
              <input type="search" inputMode="search" placeholder="Produto, código ou marca" aria-label="Buscar produto" value={texto} onChange={(e) => setTexto(e.target.value)} />
            </ComMicrofone>
            {texto && (
              <button type="button" className="cp-busca-x" aria-label="Limpar busca" onClick={() => setTexto("")}>
                <X className="ic" />
              </button>
            )}
          </label>
          <div className="cp-chips" role="group" aria-label="Filtros do catálogo">
            <button type="button" className={`cp-chip ${comEstoque ? "on" : ""}`} aria-pressed={comEstoque} onClick={() => setComEstoque((v) => !v)} data-testid="campo-com-estoque">
              Com estoque
            </button>
            {podeVerComo && (
              <button type="button" className={`cp-chip ${como ? "on" : ""}`} aria-pressed={como} onClick={() => setComo((v) => !v)} data-testid="campo-como-vendedor">
                <Eye className="ic" />Ver como vendedor
              </button>
            )}
          </div>
        </div>
        {resumo.isPending ? (
          <div className="cp-centro"><Spinner /></div>
        ) : resumo.isError ? (
          <Empty title="Não foi possível carregar o catálogo" text="Confira a conexão e tente novamente." action={<button className="btn" onClick={() => void resumo.refetch()}>Tentar novamente</button>} />
        ) : !resumo.data ? null : !resumo.data.total && semEstoque > 0 ? (
          <Empty title="Nenhum produto com estoque nesta busca" text={`O filtro «Com estoque» está ativado: há ${semEstoque} ${semEstoque === 1 ? "resultado sem estoque" : "resultados sem estoque"} nesta loja.`} action={<button type="button" className="btn" onClick={() => setComEstoque(false)} data-testid="campo-ver-sem-estoque">Ver também sem estoque</button>} />
        ) : !resumo.data.total ? (
          <Empty title={q ? "Nenhum produto encontrado" : "Catálogo vazio"} text={q ? "Verifique o nome ou o código." : comEstoque ? "Nenhum produto com estoque nesta loja." : "Nenhum produto disponível para esta loja."} />
        ) : q ? (
          <div className="cc-busca-lista">
            <Itens f={filtros} visaoCompleta={visaoCompleta} onAbrir={abrirFolha} onAdicionar={adicionar} onAlternativa={abrirAlternativa} Linha={LinhaCatalogo} aoCarregar={resultados} />
          </div>
        ) : (
          grupo && (
            <div className="cc-colunas">
              <ColunaDeGrupos grupos={grupos} escolhido={chaveGrupo(grupo)} noPedido={(g) => carrinho.qtdNoGrupo(g.id ?? null)} onEscolher={(k) => (setAberta(""), setGrupo(k))} />
              <section className="cc-lista" aria-label={grupo.nome} data-testid="campo-grupo-lista">
                <header className="cc-cab">
                  <h2>{grupo.nome}</h2>
                  <span>{grupo.quantidade} {grupo.quantidade === 1 ? "produto" : "produtos"}</span>
                </header>
                <Itens key={chaveGrupo(grupo)} grupo={chaveGrupo(grupo)} f={filtros} visaoCompleta={visaoCompleta} onAbrir={abrirFolha} onAdicionar={adicionar} onAlternativa={abrirAlternativa} Linha={LinhaCatalogo} />
              </section>
            </div>
          )
        )}
        {podeVerComo && !como && visaoCompleta && (
          <p className="cp-faixa"><Eye className="ic" />Visão do proprietário: todos os produtos, inclusive os ocultos para o vendedor</p>
        )}
        {como && (
          <p className="cp-faixa"><Storefront className="ic" />Visão do vendedor: apenas produtos com estoque ou de grupo liberado</p>
        )}
        {folha && <FolhaProduto key={`${folha.item.id}:${folha.variacaoId ?? ""}`} item={folha.item} variacaoInicial={folha.variacaoId} onAlternativa={abrirAlternativa} onClose={() => setFolha(null)} semAtalhos />}
        <Sheet open={!!foto} title={`Foto de ${foto?.nome ?? ""}`} onClose={() => setFoto(null)} wide>
          {foto && (
            <div className="cp-foto-ampliada">
              <FotoProduto id={foto.foto_id} nome={foto.nome} w={640} reserva={320} cheia />
            </div>
          )}
        </Sheet>
        {carrinho.carregado && carrinho.itens > 0 && (
          <RodapeTarefa resumo={{ rotulo: contagemDeItens(carrinho.itens), valor: brl(carrinho.totalFinal) }} acao={{ rotulo: proximo.rotulo, aoTocar: () => void nav({ to: proximo.to }) }} />
        )}
      </div>
    </DaLista.Provider>
  );
}
