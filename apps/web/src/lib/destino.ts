// Caminho do app que vem da API (aviso, fila de aprovações): o roteador quer a consulta separada do caminho.
export function destino(caminho: string) {
  const [to, consulta] = caminho.split("?");
  return consulta ? { to: to as never, search: Object.fromEntries(new URLSearchParams(consulta)) as never } : { to: to as never };
}
