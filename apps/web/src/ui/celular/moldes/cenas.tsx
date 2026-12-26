// As cenas da página de conferência: cada molde em uso e cada estado, com dados fictícios e sem API.
import { ArrowCircleDown, ArrowCircleUp, CalendarCheck, CheckCircle, ClipboardText, Clock, DotsThreeVertical, House, List, ListChecks, MapPin, Package, PencilSimple, Phone, Plus, Receipt, ShoppingCartSimple, Truck, Users, Wallet, Warning, WhatsappLogo, Barcode, CheckSquare } from "@phosphor-icons/react";
import { useNavigate, useRouter } from "@tanstack/react-router";
import { useRef, useState } from "react";
import { capitalizar } from "../../../lib/datas";
import { brl } from "../../../lib/format";
import { linkWhatsApp } from "../../../lib/whatsapp";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { plural } from "../../../lib/plural";
import { Button, Empty, Field, Input, Select, Textarea } from "../../ui";
import { BarraInferior, RodapeTarefa, type Lugar } from "../Barra";
import { EsqueletoLista, SemConexao } from "../Estados";
import { levarAoCampo } from "../falta";
import { Ficha } from "../Ficha";
import { Folha, FolhaDeAcoes, FolhaDeFiltros } from "../Folha";
import { FormularioPartes } from "../FormularioPartes";
import { somar } from "../grupos";
import { Leitor } from "../Leitor";
import { Linha, type Tom } from "../Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../ListaCelular";
import { Passos } from "../Passos";
import { primeiraFalta } from "../passos";
import { Secao } from "../Secao";
import { Tela } from "../Tela";
import { Topo, TopoSelecao } from "../Topo";
import { useSelecao } from "../useSelecao";
import { CONTAS, type Conta } from "./dados";

const nada = () => undefined;

const CENAS = [
  ["lista", "Lista com busca, grupos e seleção"],
  ["ficha", "Ficha do cliente"],
  ["formulario", "Formulário por partes"],
  ["passos", "Cadastro em etapas"],
  ["folhas", "Folhas"],
  ["leitor", "Leitura de código"],
  ["estados", "Estados da lista"],
  ["barras", "Barras por função"],
] as const;

const useIr = () => {
  const navegar = useNavigate();
  return (cena: string) => void navegar({ to: "/$cena", params: { cena } });
};
const useVoltar = () => {
  const router = useRouter();
  return () => router.history.back();
};

export function Indice() {
  const ir = useIr();
  return (
    <Tela nome="indice" topo={<Topo titulo="Moldes do celular" subtitulo="Dados fictícios" />}>
      <ul className="cel-cartao" aria-label="Cenas">
        {CENAS.map(([id, titulo]) => (
          <Linha key={id} titulo={titulo} seta aoTocar={() => ir(id)} />
        ))}
      </ul>
    </Tela>
  );
}

export function Cena({ nome }: { nome: string }) {
  if (nome === "lista") return <CenaLista />;
  if (nome === "ficha") return <CenaFicha />;
  if (nome === "formulario") return <CenaFormulario />;
  if (nome === "passos") return <CenaPassos />;
  if (nome === "folhas") return <CenaFolhas />;
  if (nome === "leitor") return <CenaLeitor />;
  if (nome === "estados") return <CenaEstados />;
  if (nome === "barras") return <CenaBarras />;
  return <Indice />;
}

// ---------- Barras ----------
type Funcao = "dono" | "vendedor" | "financeiro" | "estoque" | "entregador";

function lugares(funcao: Funcao, ir: (cena: string) => void): Lugar[] {
  const l = (id: string, rotulo: string, icone: Lugar["icone"], cena: string, extra?: Partial<Lugar>): Lugar => ({ id, rotulo, icone, aoTocar: () => ir(cena), ...extra });
  const menu = l("menu", "Menu", List, "barras", { peso: "regular" });
  const mapa: Record<Funcao, Lugar[]> = {
    dono: [l("inicio", "Início", House, "barras", { ativo: true }), l("vendas", "Vendas", Receipt, "lista"), l("novo", "Novo", Plus, "folhas", { destaque: true, peso: "bold" }), l("fin", "Financeiro", Wallet, "lista"), menu],
    vendedor: [l("hoje", "Hoje", CalendarCheck, "barras", { ativo: true }), l("clientes", "Clientes", Users, "lista"), l("vender", "Vender", ShoppingCartSimple, "passos", { destaque: true, selo: 3 }), l("pedidos", "Pedidos", ClipboardText, "lista"), menu],
    financeiro: [l("inicio", "Início", House, "barras", { ativo: true }), l("pagar", "A pagar", ArrowCircleUp, "lista"), l("nova", "Nova conta", Plus, "formulario", { destaque: true, peso: "bold" }), l("receber", "A receber", ArrowCircleDown, "lista"), menu],
    estoque: [l("inicio", "Início", House, "barras", { ativo: true }), l("produtos", "Produtos", Package, "lista"), l("ler", "Ler código", Barcode, "leitor", { destaque: true, peso: "bold" }), l("contagens", "Contagens", ListChecks, "lista"), menu],
    entregador: [l("hoje", "Hoje", CalendarCheck, "barras", { ativo: true }), l("entregas", "Entregas", Truck, "lista"), l("ler", "Ler código", Barcode, "leitor", { destaque: true, peso: "bold" }), l("clientes", "Clientes", Users, "lista"), menu],
  };
  return mapa[funcao];
}

function CenaBarras() {
  const ir = useIr();
  const voltar = useVoltar();
  const [funcao, setFuncao] = useState<Funcao>("dono");
  const nomes: Record<Funcao, string> = { dono: "Proprietário", vendedor: "Vendedor", financeiro: "Financeiro", estoque: "Estoquista", entregador: "Entregador" };
  return (
    <Tela nome="barras" topo={<Topo titulo="Barras por função" aoVoltar={voltar} />} rodape={<BarraInferior lugares={lugares(funcao, ir)} />}>
      <ul className="cel-cartao" aria-label="Funções">
        {(Object.keys(nomes) as Funcao[]).map((f) => (
          <Linha key={f} titulo={nomes[f]} valor={f === funcao ? "Em uso" : undefined} aoTocar={() => setFuncao(f)} />
        ))}
      </ul>
    </Tela>
  );
}

// ---------- Lista ----------
const SITUACAO: Record<Conta["situacao"], { texto: string; tom: Tom; icone: typeof Clock }> = {
  recebida: { texto: "Recebida", tom: "sucesso", icone: CheckCircle },
  aberta: { texto: "Em aberto", tom: "info", icone: Clock },
  atrasada: { texto: "Atrasada", tom: "perigo", icone: Warning },
};
const POR_PAGINA = 30;
// numa tela de verdade o cache da consulta guarda as páginas já vistas; aqui basta lembrar quantas, para o «voltar»
let paginasVistas = 1;

function CenaLista() {
  const ir = useIr();
  const voltar = useVoltar();
  const [busca, setBusca] = useState("");
  const [soAbertas, setSoAbertas] = useState(false);
  const [filtros, setFiltros] = useState(false);
  const [paginas, setPaginas] = useState(() => paginasVistas);
  const [outras, setOutras] = useState(false);
  const selecao = useSelecao();

  const todas = CONTAS.filter((c) => (!soAbertas || c.situacao !== "recebida") && c.nome.toLowerCase().includes(busca.trim().toLowerCase()));
  const itens = todas.slice(0, paginas * POR_PAGINA);
  const paginacao = { hasNextPage: itens.length < todas.length, isFetchingNextPage: false, fetchNextPage: () => setPaginas((paginasVistas = paginas + 1)), porPagina: POR_PAGINA, carregados: itens.length, data: { total: todas.length } };
  const marcadas = todas.filter((c) => selecao.marcados.has(c.id));

  return (
    <Tela
      nome="lista"
      topo={
        selecao.ativa ? (
          <TopoSelecao titulo={`${selecao.marcados.size} ${plural(selecao.marcados.size, "conta selecionada", "contas selecionadas")}`} aoFechar={selecao.sair} aoSelecionarTodos={() => selecao.alternarTodos(itens.map((c) => c.id))} rotuloTodos="Selecionar todas" />
        ) : (
          <Topo titulo="Contas a receber" subtitulo="Loja Centro" aoTocarSubtitulo={() => ir("folhas")} aoVoltar={voltar} acoes={[{ rotulo: "Selecionar contas", icone: CheckSquare, aoTocar: () => selecao.entrar() }]} />
        )
      }
      rodape={
        selecao.ativa ? (
          <RodapeTarefa
            resumo={{ rotulo: `${marcadas.length} ${plural(marcadas.length, "conta", "contas")}`, valor: brl(somar(marcadas, (c) => c.valor)) }}
            acao={{ rotulo: "Receber", aoTocar: selecao.sair, falta: marcadas.length ? null : { texto: "Selecione uma conta", ir: () => levarAoCampo(document.querySelector<HTMLElement>(".cel-lista")) } }}
          >
            <button type="button" className="cel-topo-bt cel-ficha-mais" aria-label="Outras ações" onClick={() => setOutras(true)}>
              <DotsThreeVertical aria-hidden="true" weight="bold" />
            </button>
          </RodapeTarefa>
        ) : (
          <BarraInferior lugares={lugares("financeiro", ir)} />
        )
      }
    >
      <BuscaCelular rotulo="Buscar conta" valor={busca} aoMudar={setBusca} aoFiltrar={() => setFiltros(true)} filtrosAtivos={soAbertas ? 1 : 0} />
      <TotalDaLista rotulo={`Total de ${todas.length} ${plural(todas.length, "conta", "contas")}`} valor={brl(somar(todas, (c) => c.valor))} />
      <ListaCelular
        consulta={{ isLoading: false, isError: false, data: itens, error: null, refetch: nada }}
        oque="as contas"
        rotulo="Contas"
        itens={itens}
        chave={(c) => c.id}
        grupos={porData<Conta>((c) => c.dia, (c) => c.valor)}
        paginacao={paginacao}
        vazio={<Empty title="Nenhuma conta encontrada" text="Altere a busca ou limpe os filtros." action={<Button onClick={() => (setBusca(""), setSoAbertas(false))}>Limpar busca e filtros</Button>} />}
        linha={(c) => (
          <Linha titulo={c.nome} secundaria={c.loja} valor={brl(c.valor)} situacao={SITUACAO[c.situacao]} selecao={selecao.daLinha(c.id)} aoSegurar={() => selecao.entrar(c.id)} aoTocar={() => ir("ficha")} testid="conta" />
        )}
      />
      <FolhaDeFiltros aberta={filtros} titulo="Filtrar contas" onFechar={() => setFiltros(false)} onLimpar={() => setSoAbertas(false)} onAplicar={() => setFiltros(false)} rotuloAplicar={`Exibir ${todas.length} ${plural(todas.length, "conta", "contas")}`}>
        <Field label="Situação">
          <Select value={soAbertas ? "abertas" : "todas"} onChange={(e) => setSoAbertas(e.target.value === "abertas")} options={[{ value: "todas", label: "Todas as contas" }, { value: "abertas", label: "Somente em aberto" }]} />
        </Field>
      </FolhaDeFiltros>
      <FolhaDeAcoes aberta={outras} onFechar={() => setOutras(false)} acoes={[{ rotulo: "Alterar vencimento", icone: CalendarCheck, aoTocar: nada }, { rotulo: "Excluir contas", icone: Warning, aoTocar: nada, perigo: true }]} />
    </Tela>
  );
}

// ---------- Ficha ----------
function CenaFicha() {
  const voltar = useVoltar();
  const ir = useIr();
  return (
    <Ficha
      nome="ficha"
      titulo="Comercial de Alimentos e Bebidas São Sebastião do Vale Encantado Ltda."
      subtitulo="Rua das Palmeiras, 1.200, Centro"
      aoVoltar={voltar}
      acoes={[{ rotulo: "Editar cliente", icone: PencilSimple, aoTocar: () => ir("formulario") }]}
      atalhos={[
        { rotulo: "WhatsApp", icone: WhatsappLogo, href: linkWhatsApp("00000000000") },
        { rotulo: "Ligar", icone: Phone, href: "tel:+5500000000000" },
        { rotulo: "Rota", icone: MapPin, aoTocar: nada },
      ]}
      dados={[
        { rotulo: "Saldo em aberto", valor: "R$ 1.234.567,89", tom: "perigo" },
        { rotulo: "Limite de crédito", valor: "R$ 2.000.000,00" },
        { rotulo: "E-mail", valor: "financeiro.contas.a.pagar@nitrous.test" },
      ]}
      acao={{ rotulo: "Vender", icone: ShoppingCartSimple, aoTocar: () => ir("passos") }}
      outrasAcoes={[{ rotulo: "Registrar visita", icone: MapPin, aoTocar: nada }, { rotulo: "Excluir cliente", icone: Warning, aoTocar: nada, perigo: true }]}
    >
      <Secao titulo="Últimas compras" acao={{ rotulo: "Ver todas", aoTocar: () => ir("lista") }}>
        <ul className="cel-cartao" aria-label="Últimas compras">
          {CONTAS.slice(0, 8).map((c) => (
            <Linha key={c.id} titulo={`Pedido ${c.id.slice(1)}`} secundaria="12/03/2025" valor={brl(c.valor)} situacao={SITUACAO[c.situacao]} seta aoTocar={nada} />
          ))}
        </ul>
      </Secao>
    </Ficha>
  );
}

// ---------- Formulário por partes ----------
function CenaFormulario() {
  const voltar = useVoltar();
  const [parte, setParte] = useState("dados");
  const [nome, setNome] = useState("");
  const [preco, setPreco] = useState("");
  const [ncm, setNcm] = useState("12");
  const [salvando, setSalvando] = useState(false);
  const campoNome = useRef<HTMLDivElement>(null);
  const campoPreco = useRef<HTMLDivElement>(null);
  const saida = useSaidaSegura(Boolean(nome || preco));
  const falta = primeiraFalta([
    { falta: !nome, texto: "Informe o nome", parte: "dados", ir: () => levarAoCampo(campoNome.current) },
    { falta: !preco, texto: "Informe o preço", parte: "precos", ir: () => levarAoCampo(campoPreco.current) },
  ]);
  return (
    <FormularioPartes
      nome="formulario"
      titulo="Editar produto"
      subtitulo={nome || "Produto sem nome"}
      aoVoltar={voltar}
      atual={parte}
      aoMudar={setParte}
      rotuloSalvar="Salvar produto"
      salvando={salvando}
      falta={falta}
      aoSalvar={() => setSalvando(true)}
      saida={saida}
      partes={[
        {
          id: "dados",
          titulo: "Dados gerais",
          conteudo: (
            <>
              <div ref={campoNome}>
                <Field label="Nome do produto">
                  <Input value={nome} onChange={(e) => setNome(e.target.value)} />
                </Field>
              </div>
              <Field label="Descrição">
                <Textarea rows={3} />
              </Field>
            </>
          ),
        },
        {
          id: "precos",
          titulo: "Preços",
          conteudo: (
            <div ref={campoPreco}>
              <Field label="Preço de venda">
                <Input inputMode="decimal" value={preco} onChange={(e) => setPreco(e.target.value)} />
              </Field>
            </div>
          ),
        },
        { id: "estoque", titulo: "Estoque", conteudo: <Field label="Estoque mínimo"><input inputMode="numeric" /></Field> },
        { id: "impostos", titulo: "Impostos", comErro: true, conteudo: <Field label="NCM" error="NCM com formato inválido"><Input inputMode="numeric" value={ncm} onChange={(e) => setNcm(e.target.value)} /></Field> },
      ]}
    />
  );
}

// ---------- Etapas ----------
function CenaPassos() {
  const voltar = useVoltar();
  const [atual, setAtual] = useState(0);
  const [nome, setNome] = useState("");
  const [cidade, setCidade] = useState("");
  const [enviado, setEnviado] = useState(false);
  const campoNome = useRef<HTMLDivElement>(null);
  const campoCidade = useRef<HTMLDivElement>(null);
  const saida = useSaidaSegura(!enviado && Boolean(nome || cidade));
  return (
    <Passos
      nome="passos"
      titulo="Novo cliente"
      atual={atual}
      aoMudar={setAtual}
      aoVoltar={voltar}
      aoConcluir={() => setEnviado(true)}
      rotuloConcluir="Cadastrar cliente"
      salvando={enviado}
      saida={saida}
      passos={[
        {
          id: "identificacao",
          titulo: "Identificação",
          falta: nome ? null : { texto: "Informe o nome", ir: () => levarAoCampo(campoNome.current) },
          conteudo: (
            <>
              <div ref={campoNome}>
                <Field label="Nome do cliente">
                  <Input value={nome} onChange={(e) => setNome(e.target.value)} />
                </Field>
              </div>
              {/* campo solto, sem estado na tela: prova que a etapa escondida guarda o que foi digitado */}
              <Field label="Apelido">
                <input />
              </Field>
            </>
          ),
        },
        {
          id: "endereco",
          titulo: "Endereço e contato",
          falta: cidade ? null : { texto: "Informe a cidade", ir: () => levarAoCampo(campoCidade.current) },
          conteudo: (
            <div ref={campoCidade}>
              <Field label="Cidade">
                <Input value={cidade} onChange={(e) => setCidade(e.target.value)} />
              </Field>
            </div>
          ),
        },
        { id: "revisao", titulo: "Revisão", conteudo: <dl className="cel-cartao cel-dados"><div><dt>Nome</dt><dd>{nome}</dd></div><div><dt>Cidade</dt><dd>{cidade}</dd></div></dl> },
      ]}
    />
  );
}

// ---------- Folhas ----------
function CenaFolhas() {
  const voltar = useVoltar();
  const [qual, setQual] = useState<"simples" | "longa" | "duas" | null>(null);
  const [segunda, setSegunda] = useState(false);
  const fechar = () => setQual(null);
  return (
    <Tela nome="folhas" topo={<Topo titulo="Folhas" aoVoltar={voltar} />}>
      <Button type="button" className="cel-bt largo" onClick={() => setQual("simples")}>Abrir folha com campo</Button>
      <Button type="button" className="cel-bt largo" onClick={() => setQual("longa")}>Abrir folha com lista longa</Button>
      <Button type="button" className="cel-bt largo" onClick={() => setQual("duas")}>Abrir folha sobre folha</Button>
      <Folha aberta={qual === "simples"} titulo="Observação do pedido" onFechar={fechar} rodape={<Button type="button" className="cel-bt primary alto" onClick={fechar}>Salvar observação</Button>}>
        <Field label="Observação">
          <input />
        </Field>
      </Folha>
      <Folha aberta={qual === "longa"} titulo="Itens do pedido" onFechar={fechar}>
        <ul className="cel-cartao" aria-label="Itens">
          {CONTAS.slice(0, 30).map((c) => (
            <Linha key={c.id} titulo={c.nome} valor={brl(c.valor)} />
          ))}
        </ul>
      </Folha>
      <Folha aberta={qual === "duas"} titulo="Forma de pagamento" onFechar={fechar}>
        <Button type="button" className="cel-bt largo" onClick={() => setSegunda(true)}>Definir parcelas</Button>
        <Folha aberta={segunda} titulo="Parcelas" onFechar={() => setSegunda(false)}>
          <Field label="Quantidade de parcelas">
            <input inputMode="numeric" />
          </Field>
        </Folha>
      </Folha>
    </Tela>
  );
}

// ---------- Leitor ----------
function CenaLeitor() {
  const voltar = useVoltar();
  const [lidos, setLidos] = useState<string[]>([]);
  return (
    <Tela nome="leitor" topo={<Topo titulo="Ler código de barras" aoVoltar={voltar} />}>
      <Leitor aoLer={(codigo) => setLidos((l) => [codigo, ...l])} resultado={lidos.length ? `Código lido: ${lidos[0]} (${lidos.length} no total)` : null} />
    </Tela>
  );
}

// ---------- Estados ----------
function CenaEstados() {
  const voltar = useVoltar();
  const [estado, setEstado] = useState("vazio");
  const [tentativas, setTentativas] = useState(0);
  const vazio = <Empty icon={<Receipt />} title="Nenhuma conta fixa cadastrada" text="Cadastre aluguel, energia e outras contas que se repetem todo mês." action={<Button className="primary">Cadastrar conta fixa</Button>} />;
  return (
    <Tela
      nome="estados"
      topo={<Topo titulo="Estados da lista" aoVoltar={voltar} busca={{ rotulo: "Buscar conta fixa", valor: "", aoMudar: nada }} />}
      rodape={estado === "gravando" ? <RodapeTarefa resumo={{ rotulo: "Total", valor: "R$ 979,90" }} acao={{ rotulo: "Pagar", aoTocar: nada, carregando: true }} /> : undefined}
    >
      <Field label="Estado">
        <Select value={estado} onChange={(e) => setEstado(e.target.value)} options={["vazio", "carregando", "erro", "sem conexão", "gravando"].map((v) => ({ value: v, label: capitalizar(v) }))} />
      </Field>
      {estado === "sem conexão" && <SemConexao atualizadoEm="9:38" detalhe="Pagamentos disponíveis após a reconexão." />}
      {estado === "carregando" && <EsqueletoLista />}
      {(estado === "vazio" || estado === "erro") && (
        <ListaCelular
          consulta={estado === "erro" ? { isLoading: false, isError: true, data: undefined, error: null, refetch: () => setTentativas((t) => t + 1) } : { isLoading: false, isError: false, data: [], error: null, refetch: nada }}
          oque="as contas fixas"
          rotulo="Contas fixas"
          itens={[] as Conta[]}
          chave={(c) => c.id}
          linha={(c) => <Linha titulo={c.nome} />}
          vazio={vazio}
        />
      )}
      {tentativas > 0 && <p role="status">{tentativas} {plural(tentativas, "nova tentativa", "novas tentativas")}</p>}
    </Tela>
  );
}
