// Etiquetas e separação dos canais no celular (CEL-08):
// filtros por situação, busca com microfone, período e conta, seleção direta para gerar etiquetas (PDF/ZPL) e lista de separação.
import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, ClipboardText, DownloadSimple, MagnifyingGlass, Printer, Truck, Warning, X } from "@phosphor-icons/react";
import { useState } from "react";
import { useDebouncedValor } from "../../../lib/debounce";
import { diaHoraBR, plural } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { useCan } from "../../../lib/session";
import { useReiniciarAoTrocar } from "../../../lib/useReiniciarAoTrocar";
import { Folha } from "../../../ui/celular/Folha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { TopoSelecao } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { ComMicrofone } from "../../../ui/Microfone";
import { Button, Empty, Field, Input, Select, Spinner } from "../../../ui/ui";
import { useBaixarArquivo } from "../../../ui/useBaixarArquivo";
import { MarcaCanal, NOME_CANAL, Paginas, POR_PAGINA, Selo, useContas } from "../comum";
import {
  ESTADO_ETIQUETA,
  FILTROS_ETIQUETAS,
  MAX_LOTE_ETIQUETAS,
  ROTULO_FALHA_ETIQUETA,
  useBaixarSeparacaoPdf,
  useEtiquetasCanaisQuery,
  useGerarEtiquetas,
  useListaSeparacaoQuery,
  useMarcarEtiquetasImpressas,
  type FalhaEtiqueta,
  type FiltroEtiqueta,
  type LoteEtiqueta,
} from "../etiquetas-regras";
import "../../vendas/celular/pos-venda-celular.css";

function ResultadoEtiquetasFolha({
  r,
  formato,
  onRepetir,
  onFechar,
}: {
  r: Schemas["GerarEtiquetasOut"] | null;
  formato: string;
  onRepetir: (ids: string[]) => void;
  onFechar: () => void;
}) {
  const [marcados, setMarcados] = useState<string[]>([]);
  useReiniciarAoTrocar(r, () => {
    setMarcados([]);
  });
  const { baixar, baixando } = useBaixarArquivo();
  const marcar = useMarcarEtiquetasImpressas((id) => setMarcados((m) => [...m, id]));
  const falhas: FalhaEtiqueta[] = r?.falhas ?? [];
  const repetiveis = falhas.filter((f) => f.repetir);

  const baixarLote = (lote: LoteEtiqueta) =>
    void baixar(`/canais/pedidos/etiquetas/${lote.id}/arquivo`, { nomePadrao: lote.nome, falha: "Não foi possível baixar as etiquetas." });

  return (
    <Folha
      aberta={Boolean(r)}
      onFechar={onFechar}
      titulo="Etiquetas de envio"
      rodape={
        <Button type="button" className="cel-bt primary alto largo" onClick={onFechar} data-testid="etiquetas-fechar">
          Fechar
        </Button>
      }
    >
      <div className="c8-pilha" data-testid="etiquetas-resultado">
        {r && r.lotes.length === 0 && <p className="c8-mudo">Nenhuma etiqueta foi gerada. Veja abaixo o motivo de cada pedido.</p>}
        {r?.lotes.map((l) => (
          <div key={l.id} className="c8-bloco" data-testid="etiquetas-lote" data-qtd={l.qtd} data-lote={l.id}>
            <div className="c8-item-topo">
              <b>{l.qtd} {l.qtd === 1 ? "etiqueta" : "etiquetas"} · {l.formato.toUpperCase()}</b>
              {marcados.includes(l.id) ? <Selo tom="ok">Impressas</Selo> : <Selo tom="info">{NOME_CANAL[l.canal] ?? l.canal}</Selo>}
            </div>
            <p className="c8-mudo">{l.nome} · disponível até {diaHoraBR(l.expira_em)}</p>
            <div className="c8-linha-acoes">
              {l.formato === "pdf" && (
                <Button type="button" className="cel-bt primary" carregando={baixando} onClick={() => baixarLote(l)} data-testid="etiquetas-imprimir">
                  <Printer aria-hidden="true" />
                  Abrir para imprimir
                </Button>
              )}
              <Button type="button" className="cel-bt" carregando={baixando} onClick={() => baixarLote(l)} data-testid="etiquetas-baixar">
                <DownloadSimple aria-hidden="true" />
                Baixar {formato === "zpl" || l.formato === "zpl" ? "ZPL" : "PDF"}
              </Button>
              {!marcados.includes(l.id) && (
                <Button type="button" className="cel-bt" carregando={marcar.isPending} onClick={() => marcar.mutate(l)} data-testid="etiquetas-marcar">
                  Marcar como impressas
                </Button>
              )}
            </div>
          </div>
        ))}
        {falhas.length > 0 && (
          <div className="c8-aviso alerta" role="note" data-testid="etiquetas-falhas">
            <div className="c8-pilha">
              <div>
                <Warning className="ic" aria-hidden="true" /> <b>{falhas.length} {falhas.length === 1 ? "pedido não incluído" : "pedidos não incluídos"}:</b>
                {falhas.map((f) => (
                  <p key={f.pedido_id} data-codigo={f.codigo} className="c8-mudo">
                    <b>{f.ext_pedido_id}</b> · {ROTULO_FALHA_ETIQUETA[f.codigo]}. {f.motivo}
                  </p>
                ))}
              </div>
              {repetiveis.length > 0 && (
                <Button type="button" className="cel-bt" onClick={() => onRepetir(repetiveis.map((f) => f.pedido_id))} data-testid="etiquetas-repetir">
                  <ArrowsClockwise aria-hidden="true" />
                  Tentar novamente os {repetiveis.length} que falharam
                </Button>
              )}
            </div>
          </div>
        )}
      </div>
    </Folha>
  );
}

function ListaSeparacaoFolha({ ids, onFechar }: { ids: string[] | null; onFechar: () => void }) {
  const lista = useListaSeparacaoQuery(ids);
  const baixar = useBaixarSeparacaoPdf(ids);
  const l = lista.data;
  const est = estadoDaLista(lista, !l || l.itens.length === 0);

  return (
    <Folha
      aberta={Boolean(ids)}
      onFechar={onFechar}
      titulo="Lista de separação"
      rodape={
        <>
          <Button type="button" className="cel-bt alto" onClick={onFechar} data-testid="separacao-fechar">Fechar</Button>
          <Button type="button" className="cel-bt primary alto" disabled={!l || l.itens.length === 0} carregando={baixar.isPending} onClick={() => baixar.mutate()} data-testid="separacao-pdf">
            <Printer aria-hidden="true" />
            Abrir PDF para imprimir
          </Button>
        </>
      }
    >
      <div className="c8-pilha" data-testid="separacao-lista">
        {est === "carregando" ? (
          <Spinner />
        ) : est === "erro" ? (
          <ErroCarregar q={lista} oque="a lista de separação" />
        ) : !l || l.itens.length === 0 ? (
          <Empty title="Nada para separar" text="Os pedidos selecionados estão cancelados ou sem itens." />
        ) : (
          <>
            <p className="c8-mudo">
              <b>{l.total_unidades}</b> {l.total_unidades === 1 ? "unidade" : "unidades"} em <b>{l.pacotes.length}</b> {l.pacotes.length === 1 ? "pacote" : "pacotes"}. O local é a loja de origem do produto.
            </p>
            {l.sem_vinculo > 0 && (
              <div className="c8-aviso alerta" role="note">
                <Warning className="ic" aria-hidden="true" /> {l.sem_vinculo} {l.sem_vinculo === 1 ? "linha" : "linhas"} sem produto vinculado ao anúncio (marcadas com «sem vínculo»). Confira pelo título do anúncio.
              </div>
            )}
            <ul className="cel-cartao lp-lista" aria-label="Lista de separação" data-testid="separacao-tabela">
              {l.itens.map((i) => (
                <LinhaProduto
                  key={`${i.loja}-${i.item_id ?? i.codigo}-${i.nome}`}
                  data-testid="separacao-item"
                  data-codigo={i.codigo}
                  foto={i.foto_id}
                  nome={i.nome}
                  secundaria={juntar(
                    i.loja,
                    <span className="mono">{i.codigo}</span>,
                    i.localizacao ? <span data-testid="localizacao">{i.localizacao}</span> : null,
                    !i.vinculado ? "sem vínculo" : null,
                  )}
                  colunas={[
                    { titulo: "Quantidade", valor: String(i.qtd) },
                    { titulo: "Pacotes", valor: String(i.pacotes) },
                  ]}
                />
              ))}
            </ul>
          </>
        )}
      </div>
    </Folha>
  );
}

export function EtiquetasCanaisCelular() {
  const can = useCan();
  const permitido = can("canais.pedidos.ver");
  const contas = useContas(permitido && can("canais.ver"));
  const [filtro, setFiltro] = useState<FiltroEtiqueta>("a_imprimir");
  const [texto, setTexto] = useState("");
  const [conta, setConta] = useState("");
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const [pagina, setPagina] = useState(1);
  const [sel, setSel] = useState<string[]>([]);
  const [formato, setFormato] = useState<"pdf" | "zpl">("pdf");
  const [reimprimir, setReimprimir] = useState(false);
  const [resultado, setResultado] = useState<Schemas["GerarEtiquetasOut"] | null>(null);
  const [separar, setSepararIds] = useState<string[] | null>(null);
  const q = useDebouncedValor(texto.trim(), 300);
  const lista = useEtiquetasCanaisQuery(filtro, q, conta, de, ate, pagina, permitido);
  useReiniciarAoTrocar([filtro, q, conta, de, ate], () => {
    setPagina(1);
    setSel([]);
  });

  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const podeEtiquetar = can("canais.pedidos.etiquetar");
  const gerar = useGerarEtiquetas(formato, reimprimir, (r) => {
    setResultado(r);
    setSel([]);
  });
  const marcaTodos = itens.length > 0 && itens.every((p) => sel.includes(p.id));
  const aoSelecionar = (ids: string[]) => setSel(ids.slice(0, MAX_LOTE_ETIQUETAS));

  if (!permitido) {
    return (
      <div className="c8-cel">
        <Tela nome="canais-etiquetas" topo={<header className="cel-topo"><div className="cel-topo-titulo"><h1>Etiquetas e separação</h1></div></header>}>
          <Empty title="Sem acesso a esta tela" text="Solicite ao administrador da empresa a permissão de ver os canais de venda." />
        </Tela>
      </div>
    );
  }

  return (
    <div className="c8-cel">
      <Tela
        nome="canais-etiquetas"
        topo={
          sel.length > 0 ? (
            <TopoSelecao
              titulo={`${sel.length} ${plural(sel.length, "pedido selecionado", "pedidos selecionados")}`}
              aoFechar={() => setSel([])}
              aoSelecionarTodos={itens.length > 0 ? () => aoSelecionar(marcaTodos ? [] : itens.map((p) => p.id)) : undefined}
              rotuloTodos={marcaTodos ? "Limpar" : "Selecionar todos"}
            />
          ) : (
            <header className="cel-topo">
              <div className="cel-topo-titulo">
                <h1>Etiquetas e separação</h1>
              </div>
            </header>
          )
        }
        rodape={
          sel.length > 0 ? (
            <div className="cel-rodape" data-testid="etiquetas-barra-lote">
              {podeEtiquetar && (
                <div className="c8-linha-acoes" style={{ width: "100%" }}>
                  <Select
                    value={formato}
                    onChange={(e) => setFormato(e.target.value as "pdf" | "zpl")}
                    aria-label="Formato da etiqueta"
                    options={[
                      { value: "pdf", label: "PDF (impressora comum)" },
                      { value: "zpl", label: "ZPL (impressora térmica)" },
                    ]}
                    data-testid="etiquetas-formato"
                  />
                  <label className="c8-linha-acoes" style={{ minHeight: 44 }}>
                    <input type="checkbox" checked={reimprimir} onChange={(e) => setReimprimir(e.target.checked)} data-testid="etiquetas-reimprimir" />
                    <span>Reimprimir</span>
                  </label>
                </div>
              )}
              <Button type="button" className="cel-bt alto" onClick={() => setSepararIds(sel)} data-testid="etiquetas-separacao">
                <ClipboardText aria-hidden="true" />
                Lista de separação
              </Button>
              {podeEtiquetar && (
                <Button type="button" className="cel-bt primary alto" carregando={gerar.isPending} onClick={() => gerar.mutate(sel)} data-testid="etiquetas-gerar">
                  <Printer aria-hidden="true" />
                  Gerar etiquetas
                </Button>
              )}
            </div>
          ) : undefined
        }
      >
        <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />

        <div className="cel-busca" role="search">
          <MagnifyingGlass className="cel-busca-lupa" aria-hidden="true" />
          <ComMicrofone aoTexto={setTexto}>
            <input
              type="search"
              enterKeyHint="search"
              autoComplete="off"
              value={texto}
              onChange={(e) => setTexto(e.target.value)}
              placeholder="Nº do pedido, do pacote, do envio ou comprador"
              aria-label="Buscar pedidos"
              data-testid="etiquetas-busca"
            />
          </ComMicrofone>
          {texto && (
            <button type="button" className="cel-topo-bt" aria-label="Limpar busca" onClick={() => setTexto("")}>
              <X aria-hidden="true" />
            </button>
          )}
        </div>

        <div className="c8-pilulas-rolo">
          <div className="cp-chips" role="group" aria-label="Situação da etiqueta">
            {FILTROS_ETIQUETAS.map((f) => (
              <button
                key={f.v}
                type="button"
                className={`cp-chip ${filtro === f.v ? "on" : ""}`}
                aria-pressed={filtro === f.v}
                onClick={() => setFiltro(f.v)}
                data-testid={`etiquetas-filtro-${f.v || "todos"}`}
              >
                {f.t}
              </button>
            ))}
          </div>
        </div>

        <div className="c8-par">
          <Field label="De">
            <Input type="date" value={de} max={ate || undefined} onChange={(e) => setDe(e.target.value)} aria-label="Pedidos a partir de" data-testid="etiquetas-de" />
          </Field>
          <Field label="Até">
            <Input type="date" value={ate} min={de || undefined} onChange={(e) => setAte(e.target.value)} aria-label="Pedidos até" data-testid="etiquetas-ate" />
          </Field>
        </div>

        {(contas.data?.length ?? 0) > 1 && (
          <Select
            value={conta}
            onChange={(e) => setConta(e.target.value)}
            placeholder="Todos os canais e contas"
            options={(contas.data ?? []).map((c) => ({ value: c.id, label: `${NOME_CANAL[c.canal] ?? c.canal} · ${c.apelido}` }))}
            aria-label="Canal e conta"
          />
        )}

        <div data-testid="etiquetas-lista">
          <ListaCelular
            consulta={lista}
            oque="os pedidos"
            rotulo="Etiquetas e separação"
            itens={itens}
            chave={(p) => p.id}
            vazio={
              <Empty
                icon={<Truck />}
                title={filtro || q || de || ate ? "Nenhum pedido com esse filtro" : "Nenhum pedido com envio ainda"}
                text={filtro || q || de || ate ? "Altere o filtro, o período ou a busca." : "Os pedidos pagos com envio pelo canal aparecem aqui para imprimir a etiqueta."}
              />
            }
            linha={(p) => {
              const e = ESTADO_ETIQUETA[p.etiqueta];
              return (
                <li className="c8-item-cartao" data-testid="etiqueta-linha" data-ext={p.ext_pedido_id} data-etiqueta={p.etiqueta}>
                  <div className="c8-item-topo">
                    <label className="c8-check-wrap">
                      <input
                        type="checkbox"
                        aria-label={`Selecionar o pedido ${p.ext_pedido_id}`}
                        checked={sel.includes(p.id)}
                        onChange={(ev) => aoSelecionar(ev.target.checked ? [...sel, p.id] : sel.filter((x) => x !== p.id))}
                      />
                    </label>
                    <div className="c8-item-info">
                      <div className="c8-linha-acoes">
                        <MarcaCanal canal={p.canal} pequena />
                        <strong className="mono">{p.ext_pedido_id}</strong>
                      </div>
                      <small>{p.comprador} · {p.conta_apelido}</small>
                      <small>Envio <span className="mono">{p.ext_envio_id}</span> · {p.qtd_itens} un ({p.itens} {p.itens === 1 ? "item" : "itens"}) · {diaHoraBR(p.criado_no_canal_em)}</small>
                      {p.etiqueta_erro && <small className="erro-txt">{p.etiqueta_erro}</small>}
                    </div>
                    <div className="c8-item-fim">
                      <Selo tom={e.tom}>{e.texto}</Selo>
                    </div>
                  </div>
                </li>
              );
            }}
          />
        </div>
        {total > POR_PAGINA && <Paginas pagina={pagina} total={total} aoMudar={setPagina} />}
      </Tela>

      <ResultadoEtiquetasFolha r={resultado} formato={formato} onRepetir={(ids) => { setResultado(null); gerar.mutate(ids); }} onFechar={() => setResultado(null)} />
      <ListaSeparacaoFolha ids={separar} onFechar={() => setSepararIds(null)} />
    </div>
  );
}
