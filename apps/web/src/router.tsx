import { createRootRoute, createRoute, createRouter, ErrorComponent, lazyRouteComponent, Outlet, redirect, useParams, type AnyRoute, type ErrorComponentProps } from "@tanstack/react-router";
import { observeLayerHistory } from "./ui/layers";
import TelaDeErro from "./lib/observabilidade/TelaDeErro";
import { session } from "./lib/session";
import { guardarRetornoOAuth } from "./lib/retorno-oauth";
import { apagar, disponivel, gravar, ler } from "./lib/armazenamento";
import { ServidorIndisponivel } from "./lib/renovar-sessao";
import { useEffect } from "react";
import { entradaCampo } from "./shell/modo-campo";
import { CadastroEmpresa, Login, carregarConfirmarEmail } from "./pages/Auth";
// «Esqueci a senha» vem junto com a entrada: por `lazyRouteComponent`, o endereço mudava com o formulário de «Entrar» ainda na tela
// (o e-mail digitado ali sumia) e a tela nova só aparecia uns 300 ms depois. «Confirme seu e-mail» é lazy, mas o pedaço é pré-carregado
// por `Auth.tsx` (`carregarConfirmarEmail`) antes de navegar, com o mesmo efeito (ROB-141) e fora do JS inicial.
import { EsqueciSenha, RedefinirSenha } from "./pages/RecuperarSenha";
import type { TipoPessoaRota } from "./pages/cadastros/comum";
import type { TipoItemRota } from "./pages/itens/comum";

const ConfirmarEmail = lazyRouteComponent(carregarConfirmarEmail, "ConfirmarEmail");
const CancelarTrocaEmail = lazyRouteComponent(carregarConfirmarEmail, "CancelarTrocaEmail");
const EmBreve = lazyRouteComponent(() => import("./pages/Inicio"), "EmBreve");

// Telas de Cadastros e Configurações carregam sob demanda (código dividido por rota).
const PessoasLista = lazyRouteComponent(() => import("./pages/cadastros/PessoasLista"), "PessoasLista");
const PessoaForm = lazyRouteComponent(() => import("./pages/cadastros/PessoaForm"), "PessoaForm");
const PessoaFicha = lazyRouteComponent(() => import("./pages/cadastros/PessoaFicha"), "PessoaFicha");
const Notificacoes = lazyRouteComponent(() => import("./pages/Notificacoes"), "Notificacoes");
const Comunicados = lazyRouteComponent(() => import("./pages/Comunicados"), "Comunicados");
const NotificacoesPreferencias = lazyRouteComponent(() => import("./pages/NotificacoesPreferencias"), "NotificacoesPreferencias");
const MigrarGestaoClick = lazyRouteComponent(() => import("./pages/migracao/MigrarGestaoClick"), "MigrarGestaoClick");
const Importar = lazyRouteComponent(() => import("./pages/cadastros/Importar"), "Importar");
const FuncionariosLista = lazyRouteComponent(() => import("./pages/cadastros/Funcionarios"), "FuncionariosLista");
const FuncionarioForm = lazyRouteComponent(() => import("./pages/cadastros/Funcionarios"), "FuncionarioForm");
const Auxiliares = lazyRouteComponent(() => import("./pages/cadastros/Auxiliares"), "Auxiliares");
const Carteira = lazyRouteComponent(() => import("./pages/cadastros/Carteira"), "Carteira");
const Gerais = lazyRouteComponent(() => import("./pages/Gerais"), "Gerais");
const PrimeiroAcesso = lazyRouteComponent(() => import("./pages/PrimeiroAcesso"), "PrimeiroAcesso");
const Marca = lazyRouteComponent(() => import("./pages/Marca"), "Marca");
const Configurar = lazyRouteComponent(() => import("./pages/configurar/Configurar"), "Configurar");
const PlataformaWhatsApp = lazyRouteComponent(() => import("./pages/PlataformaWhatsApp"), "PlataformaWhatsApp");
const AvisosEmail = lazyRouteComponent(() => import("./pages/AvisosEmail"), "AvisosEmail");
const ResumoDiario = lazyRouteComponent(() => import("./pages/ResumoDiario"), "ResumoDiario");
const Seguranca = lazyRouteComponent(() => import("./pages/Seguranca"), "Seguranca");
const Cobranca = lazyRouteComponent(() => import("./pages/Cobranca"), "Cobranca");
const Satisfacao = lazyRouteComponent(() => import("./pages/Satisfacao"), "Satisfacao");
const PesquisaPublica = lazyRouteComponent(() => import("./pages/vendas/PesquisaPublica"), "PesquisaPublica");
const PublicoLead = lazyRouteComponent(() => import("./pages/PublicoLead"), "PublicoLead");
const CanaisMensagem = lazyRouteComponent(() => import("./pages/CanaisMensagem"), "CanaisMensagem");
const Conversas = lazyRouteComponent(() => import("./pages/Conversas"), "Conversas");
const Webhooks = lazyRouteComponent(() => import("./pages/Webhooks"), "Webhooks");
const Equipes = lazyRouteComponent(() => import("./pages/Equipes"), "Equipes");
const Delegacoes = lazyRouteComponent(() => import("./pages/Delegacoes"), "Delegacoes");
const WebhookDetalhe = lazyRouteComponent(() => import("./pages/Webhooks"), "WebhookDetalhe");
const Plano = lazyRouteComponent(() => import("./pages/Plano"), "Plano");
const Fechamento = lazyRouteComponent(() => import("./pages/Fechamento"), "Fechamento");
const AprovacoesMcp = lazyRouteComponent(() => import("./pages/AprovacoesMcp"), "AprovacoesMcp");
const AprovacaoMcpDetalhe = lazyRouteComponent(() => import("./pages/AprovacoesMcp"), "AprovacaoMcpDetalhe");
const Alcada = lazyRouteComponent(() => import("./pages/Alcada"), "Alcada");
const CondicoesPagamento = lazyRouteComponent(() => import("./pages/CondicoesPagamento"), "CondicoesPagamento");
const CondicaoEditar = lazyRouteComponent(() => import("./pages/CondicoesPagamento"), "CondicaoEditar");
const EmpresaDados = lazyRouteComponent(() => import("./pages/EmpresaDados"), "EmpresaDadosPage");
const ImpostosLoja = lazyRouteComponent(() => import("./pages/ImpostosLoja"), "ImpostosLoja");
const ConfigCampo = lazyRouteComponent(() => import("./pages/ConfigCampo"), "ConfigCampo");
const Lojas = lazyRouteComponent(() => import("./pages/Configuracoes"), "Lojas");
const Grupos = lazyRouteComponent(() => import("./pages/Configuracoes"), "Grupos");
const Integracoes = lazyRouteComponent(() => import("./pages/integracoes/Integracoes"), "Integracoes");
const ChavesAPI = lazyRouteComponent(() => import("./pages/Configuracoes"), "ChavesAPI");
const ConfigEmails = lazyRouteComponent(() => import("./pages/Configuracoes"), "ConfigEmails");
const ItensLista = lazyRouteComponent(() => import("./pages/itens/ItensLista"), "ItensLista");
const ItemForm = lazyRouteComponent(() => import("./pages/itens/ItemForm"), "ItemForm");
const ItemFicha = lazyRouteComponent(() => import("./pages/itens/ItemFicha"), "ItemFicha");
const ImportarItens = lazyRouteComponent(() => import("./pages/itens/Importar"), "ImportarItens");
const ItensAuxiliares = lazyRouteComponent(() => import("./pages/itens/Auxiliares"), "ItensAuxiliares");
const Promocoes = lazyRouteComponent(() => import("./pages/itens/Promocoes"), "Promocoes");
const ReajustePrecos = lazyRouteComponent(() => import("./pages/itens/ReajustePrecos"), "ReajustePrecos");
const Etiquetas = lazyRouteComponent(() => import("./pages/itens/Etiquetas"), "Etiquetas");
const PrecosConcorrentes = lazyRouteComponent(() => import("./pages/precos/PrecosConcorrentes"), "PrecosConcorrentes");
const Movimentacoes = lazyRouteComponent(() => import("./pages/estoque/Movimentacoes"), "Movimentacoes");
const LotesVencer = lazyRouteComponent(() => import("./pages/estoque/Lotes"), "LotesVencer");
const CustosPorLoja = lazyRouteComponent(() => import("./pages/estoque/CustoLoja"), "CustosPorLoja");
const AjustesLista = lazyRouteComponent(() => import("./pages/estoque/Ajustes"), "AjustesLista");
const AjusteForm = lazyRouteComponent(() => import("./pages/estoque/Ajustes"), "AjusteForm");
const ListaEspera = lazyRouteComponent(() => import("./pages/estoque/ListaEspera"), "ListaEspera");
const ContagensLista = lazyRouteComponent(() => import("./pages/estoque/Contagens"), "ContagensLista");
const ContagemVer = lazyRouteComponent(() => import("./pages/estoque/Contagens"), "ContagemVer");
const TransferenciasLista = lazyRouteComponent(() => import("./pages/estoque/Transferencias"), "TransferenciasLista");
const TransferenciaForm = lazyRouteComponent(() => import("./pages/estoque/Transferencias"), "TransferenciaForm");
const ComprasLista = lazyRouteComponent(() => import("./pages/estoque/Compras"), "ComprasLista");
const CompraForm = lazyRouteComponent(() => import("./pages/estoque/Compras"), "CompraForm");
const CotacoesLista = lazyRouteComponent(() => import("./pages/estoque/Cotacoes"), "CotacoesLista");
const CotacaoForm = lazyRouteComponent(() => import("./pages/estoque/Cotacoes"), "CotacaoForm");
const CotacaoVer = lazyRouteComponent(() => import("./pages/estoque/Cotacoes"), "CotacaoVer");
const CotacaoPublica = lazyRouteComponent(() => import("./pages/estoque/CotacaoPublica"), "CotacaoPublica");
const PedidoCompraPublico = lazyRouteComponent(() => import("./pages/estoque/PedidoCompraPublico"), "PedidoCompraPublico");
const EstoqueAuxiliares = lazyRouteComponent(() => import("./pages/estoque/Auxiliares"), "EstoqueAuxiliares");
const FinLancamentos = lazyRouteComponent(() => import("./pages/financeiro/Lancamentos"), "LancamentosLista");
const FinLancamentoForm = lazyRouteComponent(() => import("./pages/financeiro/LancamentoForm"), "LancamentoForm");
const FinLancamentoVer = lazyRouteComponent(() => import("./pages/financeiro/LancamentoVer"), "LancamentoVer");
const FinImportarLanc = lazyRouteComponent(() => import("./pages/financeiro/ImportarLancamentos"), "ImportarLancamentos");
const FinFixas = lazyRouteComponent(() => import("./pages/financeiro/Fixas"), "ContasFixas");
const FinTransferencia = lazyRouteComponent(() => import("./pages/financeiro/Transferencia"), "Transferencia");
const FinAdiantamentos = lazyRouteComponent(() => import("./pages/financeiro/Adiantamentos"), "AdiantamentosLista");
const FinConciliacao = lazyRouteComponent(() => import("./pages/financeiro/Conciliacao"), "ConciliacaoLista");
const FinCartoes = lazyRouteComponent(() => import("./pages/financeiro/CartoesConciliacao"), "CartoesConciliacao");
const FinConciliacaoRegras = lazyRouteComponent(() => import("./pages/financeiro/ConciliacaoRegras"), "ConciliacaoRegras");
const FinConciliacaoConferir = lazyRouteComponent(() => import("./pages/financeiro/ConciliacaoConferir"), "ConciliacaoConferir");
const FinCartaoEmpresa = lazyRouteComponent(() => import("./pages/financeiro/Cartoes"), "Cartoes");
const FinAuxiliares = lazyRouteComponent(() => import("./pages/financeiro/Auxiliares"), "FinanceiroAuxiliares");
const FlexPagina = lazyRouteComponent(() => import("./pages/vendas/Flex"), "FlexPagina");
const FinCredito = lazyRouteComponent(() => import("./pages/financeiro/CreditoCliente"), "CreditoCliente");
const FinDre = lazyRouteComponent(() => import("./pages/financeiro/Dre"), "DreGerencial");
const FinOrcamento = lazyRouteComponent(() => import("./pages/financeiro/Orcamento"), "OrcamentoDespesas");
const FinFluxo = lazyRouteComponent(() => import("./pages/financeiro/FluxoCaixa"), "FluxoCaixa");
const FinBoletos = lazyRouteComponent(() => import("./pages/financeiro/Boletos"), "BoletosLista");
const FinBoletoRemessa = lazyRouteComponent(() => import("./pages/financeiro/BoletoRemessa"), "BoletoRemessa");
const FinBoletoRetorno = lazyRouteComponent(() => import("./pages/financeiro/BoletoRetorno"), "BoletoRetorno");
const FinCheques = lazyRouteComponent(() => import("./pages/financeiro/Cheques"), "ChequesLista");
const PedidosLista = lazyRouteComponent(() => import("./pages/vendas/Lista"), "PedidosLista");
const ImportarPedidos = lazyRouteComponent(() => import("./pages/vendas/Importar"), "ImportarPedidos");
const PedidoForm = lazyRouteComponent(() => import("./pages/vendas/Form"), "PedidoForm");
const PedidoVer = lazyRouteComponent(() => import("./pages/vendas/Ver"), "PedidoVer");
const VendasAuxiliares = lazyRouteComponent(() => import("./pages/vendas/Auxiliares"), "VendasAuxiliares");
const PedidoPublico = lazyRouteComponent(() => import("./pages/vendas/Documento"), "PedidoPublico");
const CatalogoPublicoPagina = lazyRouteComponent(() => import("./pages/itens/CatalogoPublico"), "CatalogoPublicoPagina");
const Impressao = lazyRouteComponent(() => import("./pages/vendas/Documento"), "Impressao");
const Cupom = lazyRouteComponent(() => import("./pages/vendas/Documento"), "Cupom");
const ListaSeparacao = lazyRouteComponent(() => import("./pages/vendas/ListaSeparacao"), "ListaSeparacao");
const ValeImpressao = lazyRouteComponent(() => import("./pages/vendas/Documento"), "ValeImpressao");
const EntregasGestor = lazyRouteComponent(() => import("./pages/vendas/Entregas"), "EntregasGestor");
const AcompanhamentoEntregas = lazyRouteComponent(() => import("./pages/vendas/AcompanhamentoEntregas"), "AcompanhamentoEntregas");
const DevolucoesLista = lazyRouteComponent(() => import("./pages/vendas/Devolucoes"), "DevolucoesLista");
const GarantiaConsulta = lazyRouteComponent(() => import("./pages/vendas/Garantia"), "GarantiaConsulta");
const DevolucaoNova = lazyRouteComponent(() => import("./pages/vendas/Devolucoes"), "DevolucaoNova");
const ValesLista = lazyRouteComponent(() => import("./pages/vendas/Vales"), "ValesLista");
const ComissoesRelatorio = lazyRouteComponent(() => import("./pages/vendas/Comissoes"), "ComissoesRelatorio");
const ComissoesFechamentos = lazyRouteComponent(() => import("./pages/vendas/ComissoesFechamento"), "ComissoesFechamentos");
const RotasVisita = lazyRouteComponent(() => import("./pages/vendas/RotasVisita"), "RotasVisita");
const CrmCampo = lazyRouteComponent(() => import("./pages/vendas/CrmCampo"), "CrmCampo");
const RelatoriosHub = lazyRouteComponent(() => import("./pages/relatorios/Hub"), "RelatoriosHub");
const RelatoriosGrupo = lazyRouteComponent(() => import("./pages/relatorios/Hub"), "RelatoriosGrupo");
const PersonalizadosLista = lazyRouteComponent(() => import("./pages/relatorios/Personalizados"), "PersonalizadosLista");
const PersonalizadoTela = lazyRouteComponent(() => import("./pages/relatorios/Personalizados"), "PersonalizadoTela");
const AgendadosTela = lazyRouteComponent(() => import("./pages/relatorios/Agendados"), "Agendados");
const RelatorioTela = lazyRouteComponent(() => import("./pages/relatorios/Relatorio"), "RelatorioTela");
const PortalCliente = lazyRouteComponent(() => import("./pages/PortalCliente"), "PortalCliente");
const DanfePublico = lazyRouteComponent(() => import("./pages/fiscal/Danfe"), "DanfePublico");
const ImpressaoLancamento = lazyRouteComponent(() => import("./pages/financeiro/ImpressaoLancamento"), "ImpressaoLancamento");
const DanfeImpressao = lazyRouteComponent(() => import("./pages/fiscal/Danfe"), "DanfeImpressao");
const NotasLista = lazyRouteComponent(() => import("./pages/fiscal/Notas"), "NotasLista");
const NotaVer = lazyRouteComponent(() => import("./pages/fiscal/Notas"), "NotaVer");
const NotaForm = lazyRouteComponent(() => import("./pages/fiscal/NotaForm"), "NotaForm");
const NotasComprasLista = lazyRouteComponent(() => import("./pages/fiscal/NotasCompras"), "NotasComprasLista");
const ImportarXML = lazyRouteComponent(() => import("./pages/fiscal/ImportarXML"), "ImportarXML");
const DivergenciasFiscais = lazyRouteComponent(() => import("./pages/fiscal/Divergencias"), "DivergenciasFiscais");
const MdfeLista = lazyRouteComponent(() => import("./pages/fiscal/Mdfe"), "MdfeLista");
const FiscalAuxiliares = lazyRouteComponent(() => import("./pages/fiscal/Auxiliares"), "FiscalAuxiliares");
const NotasServicoLista = lazyRouteComponent(() => import("./pages/fiscal/nfse/NotasServico"), "NotasServicoLista");
const NotaServicoVer = lazyRouteComponent(() => import("./pages/fiscal/nfse/NotasServico"), "NotaServicoVer");
const NotaServicoForm = lazyRouteComponent(() => import("./pages/fiscal/nfse/NotaServicoForm"), "NotaServicoForm");
const AtividadesServico = lazyRouteComponent(() => import("./pages/fiscal/nfse/Atividades"), "AtividadesServico");
const ConfigNFSePage = lazyRouteComponent(() => import("./pages/fiscal/nfse/ConfigNFSe"), "ConfigNFSePage");

// O TanStack tenta recarregar o documento quando um chunk some no deploy.
// No modo vendedor offline, deixa a falha chegar ao tratamento normal da rota.
function carregarNoCampo<T>(importar: () => Promise<T>) {
  return async () => {
    try {
      return await importar();
    } catch (erro) {
      if (!navigator.onLine) throw new Error("Não foi possível carregar a tela sem internet.", { cause: erro });
      throw erro;
    }
  };
}

const CampoLayout = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Layout")), "CampoLayout");
const CampoCatalogo = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Catalogo")), "CampoCatalogo");
const CampoApresentacao = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Apresentacao")), "CampoApresentacao");
const CampoPedido = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Pedido")), "CampoPedido");
const CampoRevisar = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Revisar")), "CampoRevisar");
const CampoRascunhos = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Rascunhos")), "CampoRascunhos");
const CampoEntregas = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Entregas")), "CampoEntregas");
const CampoRota = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Rota")), "CampoRota");
const CampoHoje = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Hoje")), "CampoHoje");
const CampoSugestao = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Sugestao")), "CampoSugestao");
const CampoMetas = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/MetasCampo")), "CampoMetas");
const CampoOportunidades = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Oportunidades")), "CampoOportunidades");
const CampoExecucao = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Execucao")), "CampoExecucao");
const Agenda = lazyRouteComponent(() => import("./pages/agenda/Agenda"), "Agenda");
const AgendaAbertos = lazyRouteComponent(() => import("./pages/agenda/Listas"), "AgendaAbertos");
const AgendaConfiguracoes = lazyRouteComponent(() => import("./pages/agenda/Listas"), "AgendaConfiguracoes");
const CampoContagem = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Contagem")), "CampoContagem");
const CampoProspeccao = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Prospeccao")), "CampoProspeccao");
const GestaoProspeccao = lazyRouteComponent(() => import("./pages/campo/Prospeccao"), "GestaoProspeccao");
const ImportarLeads = lazyRouteComponent(() => import("./pages/campo/ImportarLeads"), "ImportarLeads");
const CampoPrecos = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Precos")), "CampoPrecos");
const CampoPrecoItem = lazyRouteComponent(carregarNoCampo(() => import("./pages/campo/Precos")), "CampoPrecoItem");
const PainelTela = lazyRouteComponent(() => import("./painel/Painel"), "Painel");
const Contabilidade = lazyRouteComponent(() => import("./pages/Contabilidade"), "Contabilidade");
const ContadorEntrar = lazyRouteComponent(() => import("./pages/contador/Portal"), "ContadorEntrar");
const ContadorAceitar = lazyRouteComponent(() => import("./pages/contador/Portal"), "ContadorAceitar");
const ContadorCarteira = lazyRouteComponent(() => import("./pages/contador/Portal"), "ContadorCarteira");
const ContadorEmpresa = lazyRouteComponent(() => import("./pages/contador/Portal"), "ContadorEmpresa");
const OAuthAutorizar = lazyRouteComponent(() => import("./pages/OAuth"), "OAuthAutorizar");
const SuporteEntrar = lazyRouteComponent(() => import("./pages/SuporteEntrar"), "SuporteEntrar"); // CD-17
const AplicativosConectados = lazyRouteComponent(() => import("./pages/Configuracoes"), "AplicativosConectados");
const NumeracoesPage = lazyRouteComponent(() => import("./pages/Configuracoes"), "Numeracoes");
const NaoEncontradaNaCasca = lazyRouteComponent(() => import("./ui/NaoEncontrada"), "NaoEncontradaNaCasca");
const NaoEncontradaSemCasca = lazyRouteComponent(() => import("./ui/NaoEncontrada"), "NaoEncontradaSemCasca");
// BND-01: depois de um deploy, um index.html velho aponta para chunks que não existem mais. Erro de carga de chunk: uma recarga
// automática (guardada na sessionStorage para não entrar em laço); persistindo, mostra a tela de erro com o botão de recarregar.
const ehErroDeChunk = (e: unknown) => /Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|ChunkLoadError/i.test(e instanceof Error ? `${e.name} ${e.message}` : String(e));
const CHAVE_RECARGA_CHUNK = "nitrous:recarga-chunk";
// Sem sessionStorage gravável, vale como «já recarregou»: sem a marca, a recarga entraria em laço.
const jaRecarregou = () => ler("sessao", CHAVE_RECARGA_CHUNK) === "1" || !disponivel("sessao");
function ErroDeCarga(props: ErrorComponentProps) {
  const recarrega = ehErroDeChunk(props.error) && !jaRecarregou();
  useEffect(() => {
    if (!recarrega) return;
    gravar("sessao", CHAVE_RECARGA_CHUNK, "1");
    window.location.reload();
  }, [recarrega]);
  return recarrega ? null : <TelaDeErro {...props} />;
}
// Raiz (rotas fora da casca, como o Modo vendedor): só o erro de chunk ganha a recarga e a tela do BND-01; o resto (a tela do
// Modo vendedor que não carrega sem internet) segue com a tela padrão do roteador, como antes, sem registrar erro nem recarregar.
function ErroDaRaiz(props: ErrorComponentProps) {
  return ehErroDeChunk(props.error) ? <ErroDeCarga {...props} /> : <ErrorComponent {...props} />;
}
const root = createRootRoute({ component: Outlet, errorComponent: ErroDaRaiz });

const redirecionarConfirmacao = () => {
  if (session.confirmacao) throw redirect({ to: "/confirmar-email" });
};
const publico = async () => {
  redirecionarConfirmacao();
  try {
    if (await session.restore()) throw redirect({ to: "/" });
  } catch (e) {
    if (!(e instanceof ServidorIndisponivel)) throw e; // ROB-06: servidor fora do ar não impede de abrir a tela de login
  }
};
const login = createRoute({ getParentRoute: () => root, path: "/login", beforeLoad: publico, component: Login });
const cadastro = createRoute({ getParentRoute: () => root, path: "/cadastro", beforeLoad: publico, component: CadastroEmpresa });
const cancelarTrocaEmail = createRoute({ getParentRoute: () => root, path: "/cancelar-troca-email", component: CancelarTrocaEmail });
const confirmarEmail = createRoute({ getParentRoute: () => root, path: "/confirmar-email", component: ConfirmarEmail });
const aprovacaoLink = createRoute({ getParentRoute: () => root, path: "/a", component: lazyRouteComponent(() => import("./pages/AprovacaoLink"), "AprovacaoLink") });
const esqueciSenha = createRoute({ getParentRoute: () => root, path: "/esqueci-senha", component: EsqueciSenha });
// o link do e-mail abre aqui, com ou sem sessão (a redefinição derruba as sessões)
const redefinirSenha = createRoute({ getParentRoute: () => root, path: "/redefinir-senha", component: RedefinirSenha });
// página que o fornecedor abre pelo link do e-mail (sem login)
const pedidoCompraPublico = createRoute({ getParentRoute: () => root, path: "/pedido/$token", component: function PCP() { const { token } = useParams({ strict: false }) as { token: string }; return <PedidoCompraPublico token={token} />; } });
const cotacaoPublica = createRoute({ getParentRoute: () => root, path: "/cotacao/$token", component: function CP() { const { token } = useParams({ strict: false }) as { token: string }; return <CotacaoPublica token={token} />; } });

// pesquisa de satisfação que o cliente abre pelo link do e-mail (sem login)
const leadPublico = createRoute({ getParentRoute: () => root, path: "/lead/$token", component: function LP() { const { token } = useParams({ strict: false }) as { token: string }; return <PublicoLead token={token} />; } });
const pesquisaPublica = createRoute({ getParentRoute: () => root, path: "/pesquisa/$token", component: function PQ() { const { token } = useParams({ strict: false }) as { token: string }; return <PesquisaPublica token={token} />; } });

// proposta / link de cobrança que o cliente abre (sem login)
const pedidoPublico = createRoute({ getParentRoute: () => root, path: "/p/$token", component: function PP() { const { token } = useParams({ strict: false }) as { token: string }; return <PedidoPublico token={token} />; } });
// catálogo de produtos que o cliente abre pelo link do vendedor (sem login, só leitura; CAT-01)
const catalogoPublico = createRoute({ getParentRoute: () => root, path: "/catalogo/$token", component: function CAT() { const { token } = useParams({ strict: false }) as { token: string }; return <CatalogoPublicoPagina token={token} />; } });
// DANFE que o cliente abre pelo link do e-mail (sem login)
const danfePublico = createRoute({ getParentRoute: () => root, path: "/nfe/danfe/$token", component: function DP() { const { token } = useParams({ strict: false }) as { token: string }; return <DanfePublico token={token} />; } });
// portal do cliente: link seguro por cliente (CLI-01), sem login
const portalCliente = createRoute({ getParentRoute: () => root, path: "/portal/$token", component: function PC() { const { token } = useParams({ strict: false }) as { token: string }; return <PortalCliente token={token} />; } });
// impressão de orçamentos, vendas e DANFEs (com login, sem o menu)
const impressao = createRoute({
  getParentRoute: () => root,
  path: "/imprimir/$etapa",
  beforeLoad: async () => {
    redirecionarConfirmacao();
    if (!(await session.restore())) throw redirect({ to: "/login" });
  },
  component: function IM() { const { etapa } = useParams({ strict: false }) as { etapa: string }; return etapa === "cupom" ? <Cupom /> : etapa === "vale" ? <ValeImpressao /> : etapa === "separacao" ? <ListaSeparacao /> : etapa === "recibo" || etapa === "fatura" ? <ImpressaoLancamento modelo={etapa} /> : etapa === "danfe" ? <DanfeImpressao /> : <Impressao etapa={etapa === "venda" ? "venda" : "orcamento"} />; },
});

// BND-01: a casca (dock, paleta, sino, cabeçalho) fora do JS inicial. O chunk começa a baixar junto com a renovação da sessão
// (em paralelo, sem esperar por ela), então quem já está logado não espera nada a mais; a tela de login não a carrega.
const carregarShell = () => import("./shell/Shell");
const Shell = lazyRouteComponent(carregarShell, "Shell");

// ONB-01: «Configurar o Nitrous» em tela cheia (fora da casca do sistema), logo depois do código do e-mail
const configurar = createRoute({
  getParentRoute: () => root,
  path: "/configurar",
  validateSearch: (q: Record<string, unknown>): { passo?: string } => (typeof q.passo === "string" ? { passo: q.passo } : {}),
  beforeLoad: async () => {
    redirecionarConfirmacao();
    if (!(await session.restore())) throw redirect({ to: "/login" });
  },
  component: Configurar,
});

const app = createRoute({
  getParentRoute: () => root,
  id: "app",
  beforeLoad: async () => {
    redirecionarConfirmacao();
    const casca = carregarShell();
    casca.catch(() => undefined); // melhor-esforço: se a sessão não valer, o erro de carga não interessa; se valer, o `await` abaixo o repassa
    if (!(await session.restore())) throw redirect({ to: "/login" });
    await casca;
    apagar("sessao", CHAVE_RECARGA_CHUNK);
  },
  errorComponent: ErroDeCarga,
  component: Shell,
});

// D-11 (Rafael, 16/11/2026): o Painel é a página inicial; o Início de antes continua como o modelo «Início atual» dentro dele.
const inicio = createRoute({ getParentRoute: () => app, path: "/", beforeLoad: entradaCampo, component: PainelTela });
// /painel segue valendo (atalhos antigos): leva para a página inicial
const painel = createRoute({ getParentRoute: () => app, path: "/painel", beforeLoad: () => { throw redirect({ to: "/" }); } });
const emBreve = createRoute({ getParentRoute: () => app, path: "/em-breve/$modulo", component: EmBreve });

const pessoaRoutes = (["clientes", "fornecedores", "transportadoras"] as TipoPessoaRota[]).flatMap((rota) => {
  const lista = createRoute({ getParentRoute: () => app, path: `/cadastros/${rota}`, component: () => <PessoasLista rota={rota} /> });
  const novo = createRoute({ getParentRoute: () => app, path: `/cadastros/${rota}/novo`, component: () => <PessoaForm rota={rota} /> });
  const ficha = createRoute({ getParentRoute: () => app, path: `/cadastros/${rota}/$id`, component: function F() { const { id } = useParams({ strict: false }) as { id: string }; return <PessoaFicha key={id} rota={rota} id={id} />; } });
  const editar = createRoute({ getParentRoute: () => app, path: `/cadastros/${rota}/$id/editar`, component: function E() { const { id } = useParams({ strict: false }) as { id: string }; return <PessoaForm key={id} rota={rota} id={id} />; } });
  const r: AnyRoute[] = [lista, novo, ficha, editar];
  if (rota !== "transportadoras") r.push(createRoute({ getParentRoute: () => app, path: `/cadastros/${rota}/importar`, component: () => <Importar rota={rota as "clientes"} /> }));
  return r;
});

const itemRoutes = (["produtos", "servicos"] as TipoItemRota[]).flatMap((rota) => {
  const r: AnyRoute[] = [
    createRoute({ getParentRoute: () => app, path: `/itens/${rota}`, component: () => <ItensLista rota={rota} /> }),
    createRoute({ getParentRoute: () => app, path: `/itens/${rota}/novo`, component: () => <ItemForm rota={rota} /> }),
    createRoute({ getParentRoute: () => app, path: `/itens/${rota}/importar`, component: () => <ImportarItens rota={rota} /> }),
    createRoute({ getParentRoute: () => app, path: `/itens/${rota}/$id`, component: function F() { const { id } = useParams({ strict: false }) as { id: string }; return <ItemFicha key={id} rota={rota} id={id} />; } }),
    createRoute({ getParentRoute: () => app, path: `/itens/${rota}/$id/editar`, component: function E() { const { id } = useParams({ strict: false }) as { id: string }; return <ItemForm key={id} rota={rota} id={id} />; } }),
  ];
  return r;
});
const itensAux = createRoute({ getParentRoute: () => app, path: "/itens/auxiliares", component: ItensAuxiliares });
const precosConcorrentes = createRoute({ getParentRoute: () => app, path: "/itens/precos-concorrentes", component: PrecosConcorrentes });
const promocoes = createRoute({ getParentRoute: () => app, path: "/itens/promocoes", component: Promocoes });
const reajustePrecos = createRoute({ getParentRoute: () => app, path: "/itens/reajuste-precos", component: ReajustePrecos });
const etiquetas = createRoute({ getParentRoute: () => app, path: "/itens/etiquetas", component: Etiquetas });
const itensIdx = createRoute({ getParentRoute: () => app, path: "/itens", beforeLoad: () => { throw redirect({ to: "/itens/produtos" }); } });

const useIdParam = () => (useParams({ strict: false }) as { id: string }).id;
const estoqueRoutes: AnyRoute[] = [
  createRoute({ getParentRoute: () => app, path: "/estoque", beforeLoad: () => { throw redirect({ to: "/estoque/movimentacoes" }); } }),
  createRoute({ getParentRoute: () => app, path: "/estoque/movimentacoes", component: Movimentacoes }),
  createRoute({ getParentRoute: () => app, path: "/estoque/lotes", component: LotesVencer }),
  createRoute({ getParentRoute: () => app, path: "/estoque/custos", component: CustosPorLoja }),
  createRoute({ getParentRoute: () => app, path: "/estoque/ajustes", component: AjustesLista }),
  createRoute({ getParentRoute: () => app, path: "/estoque/ajustes/novo", component: AjusteForm }),
  createRoute({ getParentRoute: () => app, path: "/estoque/contagens", component: ContagensLista }),
  createRoute({ getParentRoute: () => app, path: "/estoque/contagens/$id", component: function CGV() { const id = useIdParam(); return <ContagemVer key={id} id={id} />; } }),
  createRoute({ getParentRoute: () => app, path: "/estoque/lista-espera", component: ListaEspera }),
  createRoute({ getParentRoute: () => app, path: "/estoque/transferencias", component: TransferenciasLista }),
  createRoute({ getParentRoute: () => app, path: "/estoque/transferencias/nova", component: TransferenciaForm }),
  createRoute({ getParentRoute: () => app, path: "/estoque/cotacoes", component: CotacoesLista }),
  createRoute({ getParentRoute: () => app, path: "/estoque/cotacoes/nova", component: () => <CotacaoForm /> }),
  createRoute({ getParentRoute: () => app, path: "/estoque/cotacoes/$id", component: function CV() { const id = useIdParam(); return <CotacaoVer key={id} id={id} />; } }),
  createRoute({ getParentRoute: () => app, path: "/estoque/cotacoes/$id/editar", component: function CE() { const id = useIdParam(); return <CotacaoForm key={id} id={id} />; } }),
  createRoute({ getParentRoute: () => app, path: "/estoque/auxiliares", component: EstoqueAuxiliares }),
  ...(["compras-produtos", "compras-servicos"] as const).flatMap((rota) => [
    createRoute({ getParentRoute: () => app, path: `/estoque/${rota}`, component: () => <ComprasLista key={rota} rota={rota} /> }),
    createRoute({ getParentRoute: () => app, path: `/estoque/${rota}/nova`, component: () => <CompraForm key={rota} rota={rota} /> }),
    createRoute({ getParentRoute: () => app, path: `/estoque/${rota}/$id/editar`, component: function CE() { const id = useIdParam(); return <CompraForm key={id} rota={rota} id={id} />; } }),
  ]),
  createRoute({ getParentRoute: () => app, path: "/estoque/compras-produtos/atrasadas", component: () => <ComprasLista key="atrasadas" rota="compras-produtos" atrasadas /> }),
];

const agendaRoutes: AnyRoute[] = [
  createRoute({ getParentRoute: () => app, path: "/agenda", component: () => <Agenda /> }),
  createRoute({ getParentRoute: () => app, path: "/agenda/equipe", component: () => <Agenda equipe /> }),
  createRoute({ getParentRoute: () => app, path: "/agenda/tarefas", component: () => <AgendaAbertos tipo="tarefa" /> }),
  createRoute({ getParentRoute: () => app, path: "/agenda/retornos", component: () => <AgendaAbertos tipo="retorno" /> }),
  createRoute({ getParentRoute: () => app, path: "/agenda/configuracoes", component: AgendaConfiguracoes }),
];

const vendasRoutes: AnyRoute[] = [
  ...(["orcamento", "venda"] as const).flatMap((etapa) => {
    const base = etapa === "venda" ? "/vendas" : "/orcamentos";
    return [
      createRoute({ getParentRoute: () => app, path: base, component: () => <PedidosLista key={etapa} etapa={etapa} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/novo`, component: () => <PedidoForm key={etapa} etapa={etapa} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/importar`, component: () => <ImportarPedidos key={etapa} etapa={etapa} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/$id`, component: function PV() { const id = useIdParam(); return <PedidoVer key={etapa + id} etapa={etapa} id={id} />; } }),
      createRoute({ getParentRoute: () => app, path: `${base}/$id/editar`, component: function PE() { const id = useIdParam(); return <PedidoForm key={etapa + id} etapa={etapa} id={id} />; } }),
    ];
  }),
  createRoute({ getParentRoute: () => app, path: "/vendas/novo-servico", component: () => <PedidoForm key="servico" etapa="venda" servico /> }),
  createRoute({ getParentRoute: () => app, path: "/vendas/auxiliares", component: VendasAuxiliares }),
  createRoute({ getParentRoute: () => app, path: "/vendas/garantia", component: GarantiaConsulta }),
  createRoute({ getParentRoute: () => app, path: "/vendas/devolucoes", component: DevolucoesLista }),
  createRoute({ getParentRoute: () => app, path: "/vendas/entregas", component: EntregasGestor }),
  createRoute({ getParentRoute: () => app, path: "/vendas/entregas/acompanhamento", component: AcompanhamentoEntregas }),
  createRoute({ getParentRoute: () => app, path: "/vendas/devolucoes/nova", component: DevolucaoNova }),
  createRoute({ getParentRoute: () => app, path: "/vendas/vale-compras", component: ValesLista }),
  createRoute({ getParentRoute: () => app, path: "/vendas/comissoes", component: ComissoesRelatorio }),
  createRoute({ getParentRoute: () => app, path: "/vendas/flex", component: FlexPagina }),
  createRoute({ getParentRoute: () => app, path: "/vendas/comissoes/fechamentos", component: ComissoesFechamentos }),
  createRoute({ getParentRoute: () => app, path: "/vendas/rotas-visita", component: RotasVisita }),
  createRoute({ getParentRoute: () => app, path: "/vendas/crm-campo", component: CrmCampo }),
];

const financeiroRoutes: AnyRoute[] = [
  createRoute({ getParentRoute: () => app, path: "/financeiro", beforeLoad: () => { throw redirect({ to: "/financeiro/contas-a-pagar" }); } }),
  ...(["pagar", "receber"] as const).flatMap((tipo) => {
    const base = tipo === "pagar" ? "/financeiro/contas-a-pagar" : "/financeiro/contas-a-receber";
    return [
      createRoute({ getParentRoute: () => app, path: base, component: () => <FinLancamentos key={tipo} tipo={tipo} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/novo`, component: () => <FinLancamentoForm key={tipo} tipo={tipo} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/importar`, component: () => <FinImportarLanc key={tipo} tipo={tipo} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/$id`, component: function LV() { const id = useIdParam(); return <FinLancamentoVer key={tipo + id} tipo={tipo} id={id} />; } }),
      createRoute({ getParentRoute: () => app, path: `${base}/$id/editar`, component: function LE() { const id = useIdParam(); return <FinLancamentoForm key={tipo + id} tipo={tipo} id={id} />; } }),
    ];
  }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/contas-fixas", component: FinFixas }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/transferencia", component: FinTransferencia }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/adiantamentos", component: FinAdiantamentos }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/cartoes", component: FinCartaoEmpresa }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/auxiliares", component: FinAuxiliares }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/conciliacao", component: FinConciliacao }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/conciliacao/regras", component: FinConciliacaoRegras }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/conciliacao/cartoes", component: FinCartoes }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/conciliacao/$id", component: function CC() { const id = useIdParam(); return <FinConciliacaoConferir key={id} id={id} />; } }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/credito-cliente", component: FinCredito }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/dre", component: FinDre }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/orcamento", component: FinOrcamento }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/fluxo-de-caixa", component: FinFluxo }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/boletos", component: FinBoletos }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/boletos/remessa", component: FinBoletoRemessa }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/boletos/retorno", component: FinBoletoRetorno }),
  createRoute({ getParentRoute: () => app, path: "/financeiro/cheques", component: FinCheques }),
];

const funcLista = createRoute({ getParentRoute: () => app, path: "/cadastros/funcionarios", component: FuncionariosLista });
const funcNovo = createRoute({ getParentRoute: () => app, path: "/cadastros/funcionarios/novo", component: () => <FuncionarioForm /> });
const funcEdit = createRoute({ getParentRoute: () => app, path: "/cadastros/funcionarios/$id", component: function FE() { const { id } = useParams({ strict: false }) as { id: string }; return <FuncionarioForm key={id} id={id} />; } });
const aux = createRoute({ getParentRoute: () => app, path: "/cadastros/auxiliares", component: Auxiliares });
const carteira = createRoute({ getParentRoute: () => app, path: "/cadastros/carteira", component: Carteira });
const prefereEmail = lazyRouteComponent(() => import("./pages/marketing/Publico"), "PreferenciasEmail");
const optInEmail = createRoute({ getParentRoute: () => root, path: "/consentimento/$token", component: prefereEmail });
const descadastroEmail = createRoute({ getParentRoute: () => root, path: "/d/$token", component: prefereEmail });
const mkCampanhasROI = createRoute({ getParentRoute: () => app, path: "/marketing/campanhas", component: lazyRouteComponent(() => import("./pages/marketing/CampanhasROI"), "CampanhasROI") });
const relatorioROI = createRoute({ getParentRoute: () => app, path: "/relatorios/roi", component: lazyRouteComponent(() => import("./pages/relatorios/ROI"), "ROI") });
const mkPromocoes = createRoute({ getParentRoute: () => app, path: "/marketing/promocoes", component: lazyRouteComponent(() => import("./pages/marketing/Promocoes"), "Promocoes") });
const mkJornadas = createRoute({ getParentRoute: () => app, path: "/marketing/jornadas", component: lazyRouteComponent(() => import("./pages/marketing/Jornadas"), "Jornadas") }); // CRM-G13
const mkBloqueios = createRoute({ getParentRoute: () => app, path: "/marketing/bloqueios", component: lazyRouteComponent(() => import("./pages/marketing/Bloqueios"), "Bloqueios") });
const mkFidelidade = createRoute({ getParentRoute: () => app, path: "/marketing/fidelidade", component: lazyRouteComponent(() => import("./pages/marketing/Fidelidade"), "Fidelidade") });
const canaisRotas = [
  createRoute({ getParentRoute: () => app, path: "/canais", component: lazyRouteComponent(() => import("./pages/canais/Contas"), "Canais") }),
  createRoute({ getParentRoute: () => app, path: "/canais/anuncios", component: lazyRouteComponent(() => import("./pages/canais/Anuncios"), "AnunciosCanais") }),
  createRoute({ getParentRoute: () => app, path: "/canais/pedidos", component: lazyRouteComponent(() => import("./pages/canais/Pedidos"), "PedidosCanais") }),
  createRoute({ getParentRoute: () => app, path: "/canais/etiquetas", component: lazyRouteComponent(() => import("./pages/canais/Etiquetas"), "EtiquetasCanais") }),
  createRoute({ getParentRoute: () => app, path: "/canais/perguntas", component: lazyRouteComponent(() => import("./pages/canais/Perguntas"), "PerguntasCanais") }),
  createRoute({ getParentRoute: () => app, path: "/canais/repasses", component: lazyRouteComponent(() => import("./pages/canais/Repasses"), "RepassesCanais") }),
  createRoute({ getParentRoute: () => app, path: "/canais/configuracoes", component: lazyRouteComponent(() => import("./pages/canais/Configuracoes"), "ConfiguracoesCanais") }),
];
const cadastrosIdx = createRoute({ getParentRoute: () => app, path: "/cadastros", beforeLoad: () => { throw redirect({ to: "/cadastros/clientes" }); } });
const cfgGerais = createRoute({ getParentRoute: () => app, path: "/configuracoes/gerais", component: Gerais });
const primeiroAcesso = createRoute({ getParentRoute: () => app, path: "/primeiro-acesso", component: PrimeiroAcesso });
const cfgMarca = createRoute({ getParentRoute: () => app, path: "/configuracoes/marca", component: Marca });
const cfgEmpresa = createRoute({ getParentRoute: () => app, path: "/configuracoes/empresa", component: EmpresaDados });
const cfgCentral = createRoute({ getParentRoute: () => app, path: "/configuracoes", component: lazyRouteComponent(() => import("./pages/ConfigCentral"), "ConfigCentral") });
const cfgLojas = createRoute({ getParentRoute: () => app, path: "/configuracoes/lojas", component: Lojas });
const cfgGrupos = createRoute({ getParentRoute: () => app, path: "/configuracoes/grupos", component: Grupos });
const fiscalRoutes: AnyRoute[] = [
  createRoute({ getParentRoute: () => app, path: "/fiscal", beforeLoad: () => { throw redirect({ to: "/fiscal/nfe" }); } }),
  ...([55, 65] as const).flatMap((modelo) => {
    const base = modelo === 55 ? "/fiscal/nfe" : "/fiscal/nfce";
    return [
      createRoute({ getParentRoute: () => app, path: base, component: () => <NotasLista key={modelo} modelo={modelo} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/novo`, component: () => <NotaForm key={modelo} modelo={modelo} /> }),
      createRoute({ getParentRoute: () => app, path: `${base}/$id`, component: function NV() { const id = useIdParam(); return <NotaVer key={modelo + id} modelo={modelo} id={id} />; } }),
      createRoute({ getParentRoute: () => app, path: `${base}/$id/editar`, component: function NE() { const id = useIdParam(); return <NotaForm key={modelo + id} modelo={modelo} id={id} />; } }),
    ];
  }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/nfse", component: NotasServicoLista }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/nfse/novo", component: () => <NotaServicoForm /> }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/nfse/atividades", component: AtividadesServico }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/nfse/configuracoes", component: ConfigNFSePage }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/nfse/$id", component: function NSV() { const id = useIdParam(); return <NotaServicoVer key={id} id={id} />; } }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/nfse/$id/editar", component: function NSE() { const id = useIdParam(); return <NotaServicoForm key={id} id={id} />; } }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/notas-compras", component: NotasComprasLista }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/importar-xml", component: () => <ImportarXML /> }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/divergencias", component: DivergenciasFiscais }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/mdfe", component: MdfeLista }),
  createRoute({ getParentRoute: () => app, path: "/fiscal/auxiliares", component: FiscalAuxiliares }),
];

const relatoriosRoutes: AnyRoute[] = [
  createRoute({ getParentRoute: () => app, path: "/relatorios", component: RelatoriosHub }),
  createRoute({ getParentRoute: () => app, path: "/relatorios/agendados", component: AgendadosTela }),
  createRoute({ getParentRoute: () => app, path: "/relatorios/personalizados", component: PersonalizadosLista }),
  createRoute({ getParentRoute: () => app, path: "/relatorios/personalizados/novo", component: PersonalizadoTela }),
  createRoute({ getParentRoute: () => app, path: "/relatorios/personalizados/$id", component: PersonalizadoTela }),
  createRoute({ getParentRoute: () => app, path: "/relatorios/$grupo", component: RelatoriosGrupo }),
  createRoute({ getParentRoute: () => app, path: "/relatorios/$grupo/$id", component: RelatorioTela }),
];

const cfgEmails = createRoute({ getParentRoute: () => app, path: "/configuracoes/emails", component: ConfigEmails });
const cfgSeguranca = createRoute({ getParentRoute: () => app, path: "/configuracoes/seguranca", component: Seguranca });
const plataformaWhatsApp = createRoute({ getParentRoute: () => app, path: "/plataforma/whatsapp", component: PlataformaWhatsApp });
const cfgAvisos = createRoute({ getParentRoute: () => app, path: "/configuracoes/avisos-email", component: AvisosEmail });
const cfgResumoDiario = createRoute({ getParentRoute: () => app, path: "/configuracoes/resumo-diario", component: ResumoDiario });
const cfgCobranca = createRoute({ getParentRoute: () => app, path: "/configuracoes/cobranca", component: Cobranca });
const cfgSatisfacao = createRoute({ getParentRoute: () => app, path: "/configuracoes/satisfacao", component: Satisfacao });
const cfgDelegacoes = createRoute({ getParentRoute: () => app, path: "/configuracoes/delegacoes", component: Delegacoes });
const cfgEquipes = createRoute({ getParentRoute: () => app, path: "/configuracoes/equipes", component: Equipes });
const cfgWebhooks = createRoute({ getParentRoute: () => app, path: "/configuracoes/webhooks", component: Webhooks });
const cfgCanais = createRoute({ getParentRoute: () => app, path: "/configuracoes/canais-mensagem", component: CanaisMensagem });
const vendasConversas = createRoute({ getParentRoute: () => app, path: "/vendas/conversas", component: Conversas });
const cfgWebhook = createRoute({ getParentRoute: () => app, path: "/configuracoes/webhooks/$id", component: function W() { const { id } = useParams({ strict: false }) as { id: string }; return <WebhookDetalhe key={id} id={id} />; } });
const cfgContabilidade = createRoute({ getParentRoute: () => app, path: "/configuracoes/contabilidade", component: Contabilidade });
// Portal do contador (CT-02): conta global, sessão própria, fora da casca da empresa.
const contadorEntrar = createRoute({ getParentRoute: () => root, path: "/contador/entrar", component: ContadorEntrar });
const contadorAceitar = createRoute({ getParentRoute: () => root, path: "/contador/aceitar", component: ContadorAceitar });
const contadorCarteira = createRoute({ getParentRoute: () => root, path: "/contador", component: ContadorCarteira });
const contadorEmpresa = createRoute({ getParentRoute: () => root, path: "/contador/empresa/$tenantId", component: function CE() { const { tenantId } = useParams({ strict: false }) as { tenantId: string }; return <ContadorEmpresa key={tenantId} tenantId={tenantId} />; } });
const planoEmpresa = createRoute({ getParentRoute: () => app, path: "/plano", component: Plano });
const cfgFechamento = createRoute({ getParentRoute: () => app, path: "/configuracoes/fechamento", component: Fechamento });
const cfgImpostos = createRoute({ getParentRoute: () => app, path: "/configuracoes/impostos-loja", component: ImpostosLoja });
const cfgCondicoes = createRoute({ getParentRoute: () => app, path: "/configuracoes/condicoes-pagamento", component: CondicoesPagamento });
const cfgCondicaoNova = createRoute({ getParentRoute: () => app, path: "/configuracoes/condicoes-pagamento/nova", component: () => <CondicaoEditar /> });
const cfgCondicaoEdit = createRoute({ getParentRoute: () => app, path: "/configuracoes/condicoes-pagamento/$id", component: function CE() { const { id } = useParams({ strict: false }) as { id: string }; return <CondicaoEditar key={id} id={id} />; } });
const cfgAprovMcp = createRoute({ getParentRoute: () => app, path: "/configuracoes/aprovacoes-mcp", component: AprovacoesMcp });
const cfgAprovMcpPedido = createRoute({ getParentRoute: () => app, path: "/configuracoes/aprovacoes-mcp/$id", component: function AM() { const { id } = useParams({ strict: false }) as { id: string }; return <AprovacaoMcpDetalhe key={id} id={id} />; } });
const cfgAlcada = createRoute({ getParentRoute: () => app, path: "/configuracoes/alcada", component: Alcada });
const cfgCampo = createRoute({ getParentRoute: () => app, path: "/configuracoes/vendas-campo", component: ConfigCampo });
const cfgIntegracoes = createRoute({ getParentRoute: () => app, path: "/configuracoes/integracoes", component: Integracoes });
const cfgChaves = createRoute({ getParentRoute: () => app, path: "/configuracoes/chaves-api", component: ChavesAPI });
const cfgMigracao = createRoute({ getParentRoute: () => app, path: "/configuracoes/migracao-gestaoclick", component: MigrarGestaoClick });

const oauthAutorizar = createRoute({ getParentRoute: () => root, path: "/oauth/autorizar", component: OAuthAutorizar, beforeLoad: async () => { if (!(await session.restore())) { guardarRetornoOAuth(window.location.pathname + window.location.search); redirecionarConfirmacao(); throw redirect({ to: "/login" }); } } });
const cfgNumeracoes = createRoute({ getParentRoute: () => app, path: "/configuracoes/numeracoes", component: NumeracoesPage });
const notificacoes = createRoute({ getParentRoute: () => app, path: "/notificacoes", component: Notificacoes });
const comunicados = createRoute({ getParentRoute: () => app, path: "/comunicados", component: Comunicados });
const notificacoesPrefs = createRoute({ getParentRoute: () => app, path: "/notificacoes/preferencias", component: NotificacoesPreferencias });
const cfgApps = createRoute({ getParentRoute: () => app, path: "/configuracoes/aplicativos", component: AplicativosConectados });
// Modo vendedor (VC-02): fora do Shell (sem dock nem cabeçalho do ERP), com a própria barra inferior.
const campo = createRoute({ getParentRoute: () => root, path: "/campo", beforeLoad: async () => { redirecionarConfirmacao(); if (session.suporte) throw redirect({ to: "/" }); if (!(await session.restoreCampo())) throw redirect({ to: "/login" }); }, component: CampoLayout });
const suporteEntrar = createRoute({ getParentRoute: () => root, path: "/suporte-entrar", component: SuporteEntrar }); // CD-17: sem sessão
const campoTree = campo.addChildren([
  createRoute({ getParentRoute: () => campo, path: "/", component: CampoCatalogo }),
  createRoute({ getParentRoute: () => campo, path: "/pedido", component: CampoPedido }),
  createRoute({ getParentRoute: () => campo, path: "/revisar", component: CampoRevisar }),
  createRoute({ getParentRoute: () => campo, path: "/cliente", component: CampoApresentacao }),
  createRoute({ getParentRoute: () => campo, path: "/rascunhos", component: CampoRascunhos }),
  createRoute({ getParentRoute: () => campo, path: "/entregas", component: CampoEntregas }),
  createRoute({ getParentRoute: () => campo, path: "/entregas/$id", component: CampoEntregas }),
  createRoute({ getParentRoute: () => campo, path: "/rota", component: CampoRota }),
  createRoute({ getParentRoute: () => campo, path: "/hoje", component: CampoHoje }),
  createRoute({ getParentRoute: () => campo, path: "/sugestao", component: CampoSugestao }),
  createRoute({ getParentRoute: () => campo, path: "/metas", component: CampoMetas }),
  createRoute({ getParentRoute: () => campo, path: "/oportunidades", component: CampoOportunidades }),
  createRoute({ getParentRoute: () => campo, path: "/execucao/$clienteId", component: CampoExecucao }),
  createRoute({ getParentRoute: () => campo, path: "/contagem", component: CampoContagem }),
  createRoute({ getParentRoute: () => campo, path: "/prospeccao", component: CampoProspeccao }),
  createRoute({ getParentRoute: () => campo, path: "/prospeccao/$id", component: CampoProspeccao }),
  createRoute({ getParentRoute: () => campo, path: "/precos", component: CampoPrecos }),
  createRoute({ getParentRoute: () => campo, path: "/precos/$itemId", component: CampoPrecoItem }),
  // UX-31: endereço inexistente dentro do Modo vendedor fica no layout e na guarda do campo (não cai na casca do ERP, que exige a sessão do ERP)
  createRoute({ getParentRoute: () => campo, path: "$", component: NaoEncontradaSemCasca }),
]);
// Só as rotas de conteúdo recebem a tela de erro, dentro do Shell.
const rotasDoApp = [
  inicio, painel, notificacoes, notificacoesPrefs, comunicados, emBreve, cadastrosIdx, mkBloqueios, mkFidelidade, mkPromocoes, mkJornadas, mkCampanhasROI, relatorioROI,
  ...(canaisRotas as unknown as (typeof inicio)[]),
  ...(pessoaRoutes as unknown as (typeof inicio)[]), funcLista, funcNovo, funcEdit, aux,
  carteira,
  createRoute({ getParentRoute: () => app, path: "/cadastros/prospeccao", component: GestaoProspeccao }),
  createRoute({ getParentRoute: () => app, path: "/cadastros/prospeccao/importar", component: ImportarLeads }),
  createRoute({ getParentRoute: () => app, path: "/cadastros/prospeccao/$id", component: GestaoProspeccao }),
  cfgCentral, primeiroAcesso, cfgGerais, cfgMarca, cfgLojas, cfgEmpresa, cfgGrupos, cfgChaves, cfgIntegracoes,
  cfgNumeracoes, plataformaWhatsApp, cfgEmails, cfgAvisos, cfgResumoDiario, cfgSeguranca, planoEmpresa, cfgFechamento, cfgContabilidade, cfgCobranca, cfgSatisfacao, cfgEquipes, cfgDelegacoes, cfgWebhooks, cfgWebhook, cfgCanais, vendasConversas,
  cfgCondicoes, cfgCondicaoNova, cfgCondicaoEdit, cfgAlcada, cfgAprovMcp, cfgAprovMcpPedido,
  cfgImpostos, cfgCampo, cfgApps, cfgMigracao,
  ...(itemRoutes as unknown as (typeof inicio)[]), itensAux, promocoes, etiquetas, reajustePrecos, precosConcorrentes, itensIdx,
  ...(estoqueRoutes as unknown as (typeof inicio)[]),
  ...(agendaRoutes as unknown as (typeof inicio)[]),
  ...(vendasRoutes as unknown as (typeof inicio)[]),
  ...(financeiroRoutes as unknown as (typeof inicio)[]),
  ...(fiscalRoutes as unknown as (typeof inicio)[]),
  ...(relatoriosRoutes as unknown as (typeof inicio)[]),
];
// UX-31: endereço que nenhuma rota atende cai aqui, dentro da casca (dock e topo ficam). Fica por último: o roteador dá ao `$` a menor prioridade;
// `/campo/...` tem o próprio `$` (acima) e por isso não cai neste.
rotasDoApp.push(createRoute({ getParentRoute: () => app, path: "$", component: NaoEncontradaNaCasca }) as unknown as (typeof inicio));
for (const rota of rotasDoApp) rota.update({ errorComponent: ErroDeCarga });

const tree = root.addChildren([
  campoTree,
  oauthAutorizar, suporteEntrar, contadorEntrar, contadorAceitar, contadorCarteira, contadorEmpresa,
  login,
  confirmarEmail,
  aprovacaoLink,
  cancelarTrocaEmail,
  cadastro,
  esqueciSenha,
  redefinirSenha,
  cotacaoPublica,
  pedidoCompraPublico,
  pesquisaPublica,
  leadPublico,
  optInEmail,
  descadastroEmail,
  pedidoPublico,
  catalogoPublico,
  danfePublico,
  portalCliente,
  impressao,
  configurar,
  app.addChildren(rotasDoApp),
]);

// `defaultNotFoundComponent` é só rede de segurança (UX-31): depois dos dois `$` nenhum endereço fica sem rota.
export const router = createRouter({ routeTree: tree, defaultPreload: "intent", defaultPendingMs: 150, defaultNotFoundComponent: NaoEncontradaSemCasca });
observeLayerHistory(router.history);

