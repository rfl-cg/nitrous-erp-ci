// Desenha somente a geometria visível do ERP. Não lê texto, imagens, valores,
// atributos ou pixels da página. A miniatura usa o mesmo PNG do anexo.
export function capturaMascarada(): string {
  const canvas = document.createElement("canvas");
  const escala = Math.min(1, 640 / innerWidth, 480 / innerHeight);
  canvas.width = Math.round(innerWidth * escala);
  canvas.height = Math.round(innerHeight * escala);
  const ctx = canvas.getContext("2d");
  if (!ctx) return "";
  const estilo = getComputedStyle(document.documentElement);
  const cor = (nome: string) => estilo.getPropertyValue(nome).trim();
  ctx.scale(escala, escala);
  ctx.fillStyle = cor("--bg");
  ctx.fillRect(0, 0, innerWidth, innerHeight);

  const pintar = (seletor: string, tinta: string, barra = false) => {
    ctx.fillStyle = cor(tinta);
    for (const el of [...document.querySelectorAll(seletor)].slice(0, 600)) {
      if (getComputedStyle(el).visibility !== "visible") continue;
      const { x, y, width, height, bottom, right } = el.getBoundingClientRect();
      if (!width || !height || bottom <= 0 || right <= 0 || y >= innerHeight || x >= innerWidth) continue;
      const altura = barra ? Math.min(12, height / 2) : height;
      ctx.fillRect(x, y + (height - altura) / 2, barra ? 80 : width, altura);
    }
  };
  pintar(".top, .dock, .page :is(.card, .panel, table)", "--surface");
  pintar(".top :is(.brand, .filial-btn, .search, .avatar, .icon-btn), .dock a, .page :is(h1, h2, h3, p, label, input, textarea, select, th, td, .btn)", "--border-strong", true);
  return canvas.toDataURL("image/png").split(",")[1] ?? "";
}
