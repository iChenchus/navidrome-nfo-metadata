# navidrome-nfo-metadata

Agente de metadatos para [Navidrome](https://www.navidrome.org) que lee los `artist.nfo` y `album.nfo` de estilo Kodi guardados en las carpetas de la biblioteca. Con él, Navidrome enseña tus propias biografías, una ficha corta del grupo (formación, integrantes) y las notas de cada disco, y si un artista o un disco no tiene nfo, pasa al siguiente agente de la lista (Apple Music, Last.fm...).

Está probado con Navidrome 0.65.0.

## Qué lee

**artist.nfo**, en la carpeta del artista:

| Etiqueta | Uso |
|---|---|
| `<biography>` | Biografía. Si falta, se usa `<outline>` |
| `<formed>`, `<disbanded>`, `<yearsactive>`, `<born>`, `<died>` | Ficha de una sola línea delante de la biografía. `<yearsactive>` se omite si no aporta ningún año nuevo respecto a formación y disolución |
| `<member>` (repetible) | Integrantes, en la misma ficha. Etiqueta propia de este plugin, fuera del estándar de Kodi |
| `<musicbrainzartistid>` | MBID del artista y enlace a MusicBrainz |
| `<thumb>` con URL http(s) | Foto del artista (se ignoran `fanart`, `banner`, etc.) |

**album.nfo**, en la carpeta del disco:

| Etiqueta | Uso |
|---|---|
| `<review>` | Notas del disco. Si falta, se usa `<outline>` |
| `<title>` | Sirve para emparejar el nfo con el disco |
| `<musicbrainzalbumid>` | Emparejado por MBID y enlace a MusicBrainz |
| `<musicbrainzreleasegroupid>` | Enlace a MusicBrainz si no hay ID de release |
| `<thumb>` con URL http(s) | Portada externa (Navidrome prefiere siempre la portada local) |

El texto puede ser plano o llevar HTML sencillo (`<br>`, `<b>`, `<i>`, `<a>`). Si es texto plano, los saltos de línea se convierten en `<br>`. Si lleva HTML, mételo en un bloque `CDATA` para que el XML no se rompa:

```xml
<review><![CDATA[Grabado en <b>Dallas</b> en 1990.<br>Producido por Terry Date.]]></review>
```

La ficha va en una sola línea porque la web de Navidrome y apps como NaviBeat solo enseñan las 3 o 4 primeras líneas hasta que se despliega el texto.

La web de Navidrome limpia el HTML con DOMPurify antes de mostrarlo. Las apps cliente hacen cada una lo suyo, así que conviene no pasarse con el formato.

Se aceptan ficheros en UTF-8 (con o sin BOM), Windows-1252 y Latin-1.

## Cómo encuentra las carpetas

**Artista.** Busca `<biblioteca>[/subruta]/<Artista>/artist.nfo`. Primero prueba el nombre exacto, después sin distinguir mayúsculas y por último ignorando tildes y signos (así `AC/DC` encuentra la carpeta `AC_DC` y `Mago de Oz` encuentra `Mägo de Oz`). Este último intento solo vale si una única carpeta encaja. Si hay varias bibliotecas, mira en todas y se queda con el primer nfo válido. Si Navidrome conoce el MBID del artista y el nfo trae otro distinto, ese nfo se considera de un homónimo y se ignora.

**Disco.** Recorre la carpeta del artista hasta la profundidad configurada (3 por defecto) y lee todos los `album.nfo`. Da igual cómo esté organizado:

```
Pantera/
├── artist.nfo
├── Albumes/1990 - Cowboys from Hell/album.nfo
├── Directos/1997 - Official Live 101 Proof/album.nfo
└── Singles EP/1994 - Planet Caravan/album.nfo
```

El emparejado se hace por este orden:
1. MBID del disco, si Navidrome lo tiene y el nfo también.
2. `<title>` del nfo contra el nombre del disco, ignorando mayúsculas, tildes y signos.
3. Para los nfo sin `<title>`, el nombre de la carpeta, quitando el año delante o detrás (`1997 - Reload`, `Reload (1997)`), tiene que ser exactamente el del disco, y solo si hay una carpeta así.

Solo cuentan los nfo que traen lo que se ha pedido. Si hay dos ediciones del mismo disco y solo una tiene `<review>`, las notas salen de esa.

Los discos se buscan en la carpeta de su **artista del álbum**. Los recopilatorios de varios artistas que no cuelguen de una carpeta con ese nombre no se encuentran.

## Instalación

1. Descarga `nfo-metadata.ndp` de [Releases](../../releases) y déjalo en la carpeta de plugins de Navidrome (por defecto `/data/plugins`).
2. En Navidrome, como administrador: menú de usuario > Plugins > NFO Metadata. Dale acceso a las bibliotecas y actívalo.
3. Ponlo el primero en los agentes, para que tus nfo ganen y lo demás caiga a los servicios en línea:

   ```yaml
   ND_AGENTS: "nfo-metadata,apple-music,lastfm"
   ```

El nombre del agente es el del fichero `.ndp` sin la extensión.

### Cuándo se ven los cambios

Navidrome guarda lo que devuelven los agentes. La información de artista se refresca cada 24 horas y la de los discos cada 7 días, en segundo plano al abrir la página. Si editas un nfo, el cambio aparece cuando caduca esa caché.

## Configuración

| Opción | Por defecto | Qué hace |
|---|---|---|
| Ficha delante de la biografía | sí | Antepone formación, integrantes, etc. |
| Profundidad de búsqueda de album.nfo | 3 | Niveles de subcarpetas que se miran dentro del artista |
| Subruta de las carpetas de artista | vacía | Solo si los artistas no cuelgan de la raíz de la biblioteca |

## Compilar

Hace falta Go 1.25 o posterior y TinyGo 0.45.

```sh
make test
make package   # genera nfo-metadata.ndp
```

## Ejemplo de artist.nfo

```xml
<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<artist>
  <name>Pantera</name>
  <musicbrainzartistid>541f16f5-ad7a-428e-af89-9fa1b16d3c9c</musicbrainzartistid>
  <formed>1981, Arlington (Texas)</formed>
  <disbanded>2003</disbanded>
  <member>Phil Anselmo (voz)</member>
  <member>Dimebag Darrell (guitarra)</member>
  <member>Rex Brown (bajo)</member>
  <member>Vinnie Paul (batería)</member>
  <biography>Grupo de groove metal de Texas.

Segundo párrafo.</biography>
</artist>
```

En Navidrome sale así:

> **Formación:** 1981, Arlington (Texas) · **Disolución:** 2003 · **Integrantes:** Phil Anselmo (voz), Dimebag Darrell (guitarra), Rex Brown (bajo), Vinnie Paul (batería)
>
> Grupo de groove metal de Texas.
>
> Segundo párrafo.

## Origen

La parte de artistas parte de la idea de [metalheim/navidrome-plugin-artist-nfo-metadata](https://github.com/metalheim/navidrome-plugin-artist-nfo-metadata), escrita de nuevo y ampliada con los discos, la ficha del grupo y un emparejado más tolerante.

Licencia MIT.
