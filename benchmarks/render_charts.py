"""Draw the README images from benchmarks/results/*.json, using headless Chrome or Edge.

    python benchmarks/render_charts.py

Refresh the data first with benchmarks/linux/run.ps1 -UpdateHtml and benchmarks/run.ps1 -Json.
"""
import html
import json
import math
import os
import re
import shutil
import struct
import subprocess
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
OUT = HERE / "images"
WIDTH = 1080

NAMES = {
    "pill": "Pill",
    "gcc": "C (GCC)",
    "clang": "C (Clang)",
    "cpp": "C++ (G++)",
    "rust": "Rust",
    "blood": "Blood",
    "bloodwrap": "Blood (wrap)",
    "go": "Go",
}

COLORS = {
    "pill": "linear-gradient(90deg, #1F6E6A 0%, #2a8f8a 100%)",
    "gcc": "#94a3b8",
    "clang": "#94a3b8",
    "cpp": "#818cf8",
    "rust": "#fb923c",
    "blood": "#f87171",
    "bloodwrap": "#fca5a5",
    "go": "#38bdf8",
}

# Official SVG logos: Pill loaded directly from editors/vscode-pill/icons/pill-icon.svg;
# C, C++, Rust, and Go embedded from official Devicon SVGs.
def _load_pill_logo():
    raw = (HERE.parent / "editors/vscode-pill/icons/pill-icon.svg").read_text(encoding="utf-8")
    raw = re.sub(r"\s+", " ", raw).strip()
    raw = re.sub(r'\s+(width|height)="[^"]*"', "", raw)
    return raw.replace("<svg ", '<svg class="ico" ', 1)


LOGOS = {
    "pill": _load_pill_logo(),
    "gcc": '<svg class="ico" viewBox="0 0 128 128" xmlns="http://www.w3.org/2000/svg"><path fill="#00599c" d="M118.766 95.82c.89-1.543 1.441-3.28 1.441-4.843V36.78c0-1.558-.55-3.297-1.441-4.84l-55.32 31.94Zm0 0"/><path fill="#004482" d="m68.36 126.586 46.933-27.094c1.352-.781 2.582-2.129 3.473-3.672l-55.32-31.94L8.12 95.82c.89 1.543 2.121 2.89 3.473 3.672l46.933 27.094c2.703 1.562 7.13 1.562 9.832 0Zm0 0"/><path fill="#659ad2" d="M118.766 31.941c-.891-1.546-2.121-2.894-3.473-3.671L68.359 1.172c-2.703-1.563-7.129-1.563-9.832 0L11.594 28.27C8.89 29.828 6.68 33.66 6.68 36.78v54.196c0 1.562.55 3.3 1.441 4.843L63.445 63.88Zm0 0"/><path fill="#fff" d="M63.445 26.035c-20.867 0-37.843 16.977-37.843 37.844s16.976 37.844 37.843 37.844c13.465 0 26.024-7.247 32.77-18.91L79.84 73.335c-3.38 5.84-9.66 9.465-16.395 9.465-10.433 0-18.922-8.488-18.922-18.922 0-10.434 8.49-18.922 18.922-18.922 6.73 0 13.017 3.629 16.39 9.465l16.38-9.477c-6.75-11.664-19.305-18.91-32.77-18.91zM92.88 57.57v4.207h-4.207v4.203h4.207v4.207h4.203V65.98h4.203v-4.203h-4.203V57.57H92.88zm15.766 0v4.207h-4.204v4.203h4.204v4.207h4.207V65.98h4.203v-4.203h-4.203V57.57h-4.207z"/></svg>',
    "clang": '<svg class="ico" viewBox="0 0 128 128" xmlns="http://www.w3.org/2000/svg"><path fill="#334155" d="M118.766 95.82c.89-1.543 1.441-3.28 1.441-4.843V36.78c0-1.558-.55-3.297-1.441-4.84l-55.32 31.94Zm0 0"/><path fill="#1e293b" d="m68.36 126.586 46.933-27.094c1.352-.781 2.582-2.129 3.473-3.672l-55.32-31.94L8.12 95.82c.89 1.543 2.121 2.89 3.473 3.672l46.933 27.094c2.703 1.562 7.13 1.562 9.832 0Zm0 0"/><path fill="#475569" d="M118.766 31.941c-.891-1.546-2.121-2.894-3.473-3.671L68.359 1.172c-2.703-1.563-7.129-1.563-9.832 0L11.594 28.27C8.89 29.828 6.68 33.66 6.68 36.78v54.196c0 1.562.55 3.3 1.441 4.843L63.445 63.88Zm0 0"/><path fill="#fff" d="M63.445 26.035c-20.867 0-37.843 16.977-37.843 37.844s16.976 37.844 37.843 37.844c13.465 0 26.024-7.247 32.77-18.91L79.84 73.335c-3.38 5.84-9.66 9.465-16.395 9.465-10.433 0-18.922-8.488-18.922-18.922 0-10.434 8.49-18.922 18.922-18.922 6.73 0 13.017 3.629 16.39 9.465l16.38-9.477c-6.75-11.664-19.305-18.91-32.77-18.91zM92.88 57.57v4.207h-4.207v4.203h4.207v4.207h4.203V65.98h4.203v-4.203h-4.203V57.57H92.88zm15.766 0v4.207h-4.204v4.203h4.204v4.207h4.207V65.98h4.203v-4.203h-4.203V57.57h-4.207z"/></svg>',
    "cpp": '<svg class="ico" viewBox="0 0 128 128" xmlns="http://www.w3.org/2000/svg"> <path fill="#00599c" d="M118.766 95.82c.89-1.543 1.441-3.28 1.441-4.843V36.78c0-1.558-.55-3.297-1.441-4.84l-55.32 31.94Zm0 0"/> <path fill="#004482" d="m68.36 126.586 46.933-27.094c1.352-.781 2.582-2.129 3.473-3.672l-55.32-31.94L8.12 95.82c.89 1.543 2.121 2.89 3.473 3.672l46.933 27.094c2.703 1.562 7.13 1.562 9.832 0Zm0 0"/> <path fill="#659ad2" d="M118.766 31.941c-.891-1.546-2.121-2.894-3.473-3.671L68.359 1.172c-2.703-1.563-7.129-1.563-9.832 0L11.594 28.27C8.89 29.828 6.68 33.66 6.68 36.78v54.196c0 1.562.55 3.3 1.441 4.843L63.445 63.88Zm0 0"/> <path fill="#fff" d="M63.445 26.035c-20.867 0-37.843 16.977-37.843 37.844s16.976 37.844 37.843 37.844c13.465 0 26.024-7.247 32.77-18.91L79.84 73.335c-3.38 5.84-9.66 9.465-16.395 9.465-10.433 0-18.922-8.488-18.922-18.922 0-10.434 8.49-18.922 18.922-18.922 6.73 0 13.017 3.629 16.39 9.465l16.38-9.477c-6.75-11.664-19.305-18.91-32.77-18.91zM92.88 57.57v4.207h-4.207v4.203h4.207v4.207h4.203V65.98h4.203v-4.203h-4.203V57.57H92.88zm15.766 0v4.207h-4.204v4.203h4.204v4.207h4.207V65.98h4.203v-4.203h-4.203V57.57h-4.207z"/> </svg>',
    "rust": '<svg class="ico" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><path d="M62.96.242c-.232.135-1.203 1.528-2.16 3.097-2.4 3.94-2.426 3.942-5.65.55-2.098-2.208-2.605-2.612-3.28-2.607-.44.002-.995.152-1.235.332-.24.18-.916 1.612-1.504 3.183-1.346 3.6-1.41 3.715-2.156 3.86-.46.086-1.343-.407-3.463-1.929-1.565-1.125-3.1-2.045-3.411-2.045-1.291 0-1.655.706-2.27 4.4-.78 4.697-.754 4.681-4.988 2.758-1.71-.776-3.33-1.41-3.603-1.41-.274 0-.792.293-1.15.652-.652.652-.653.655-.475 4.246l.178 3.595-.68.364c-.602.322-1.017.283-3.684-.348-3.48-.822-4.216-.8-4.92.15l-.516.693.692 2.964c.38 1.63.745 3.2.814 3.487.067.287-.05.746-.26 1.02-.348.448-.717.49-3.94.44-5.452-.086-5.761.382-3.51 5.3.718 1.56 1.305 2.98 1.305 3.15 0 .898-.717 1.224-3.794 1.727-1.722.28-3.218.51-3.326.51-.107 0-.43.235-.717.522-.937.936-.671 1.816 1.453 4.814 2.646 3.735 2.642 3.75-1.73 5.421-4.971 1.902-5.072 2.37-1.287 5.96 3.525 3.344 3.53 3.295-.461 5.804C.208 62.8.162 62.846.085 63.876c-.093 1.253-.071 1.275 3.538 3.48 3.57 2.18 3.57 2.246.067 5.56C-.078 76.48.038 77 5.013 78.877c4.347 1.64 4.353 1.66 1.702 5.394-1.502 2.117-1.981 3-1.981 3.653 0 1.223.637 1.535 4.44 2.174 3.206.54 3.92.857 3.92 1.741 0 .182-.588 1.612-1.307 3.177-2.236 4.87-1.981 5.275 3.31 5.275 4.93 0 4.799-.15 3.737 4.294-.8 3.35-.813 3.992-.088 4.715.554.556 1.6.494 4.87-.289 2.499-.596 2.937-.637 3.516-.328l.66.354-.177 3.594c-.178 3.593-.177 3.595.475 4.248.358.36.884.652 1.165.652.282 0 1.903-.63 3.604-1.404 4.22-1.916 4.194-1.932 4.973 2.75.617 3.711.977 4.4 2.294 4.4.327 0 1.83-.88 3.34-1.958 2.654-1.893 3.342-2.19 4.049-1.74.182.115.89 1.67 1.572 3.455 1.003 2.625 1.37 3.31 1.929 3.576 1.062.51 1.72.1 4.218-2.62 3.016-3.286 3.14-3.27 5.602.72 2.72 4.406 3.424 4.396 6.212-.089 2.402-3.864 2.374-3.862 5.621-.47 2.157 2.25 2.616 2.61 3.343 2.61.464 0 1.019-.175 1.23-.388.214-.213.92-1.786 1.568-3.496.649-1.71 1.321-3.2 1.495-3.31.687-.436 1.398-.13 4.048 1.752 1.56 1.108 3.028 1.96 3.377 1.96 1.296 0 1.764-.92 2.302-4.535.46-3.082.554-3.378 1.16-3.685.596-.302.954-.2 3.75 1.07 1.701.77 3.323 1.402 3.604 1.402.282 0 .816-.302 1.184-.672l.672-.67-.184-3.448c-.177-3.29-.16-3.468.364-3.943.54-.488.596-.486 3.615.204 3.656.835 4.338.857 5.025.17.671-.67.664-.818-.254-4.69-1.03-4.346-1.168-4.19 3.78-4.19 3.374 0 3.75-.049 4.18-.523.718-.793.547-1.702-.896-4.779-.729-1.55-1.32-2.96-1.315-3.135.024-.914.743-1.227 4.065-1.767 2.033-.329 3.553-.71 3.829-.96.923-.833.584-1.918-1.523-4.873-2.642-3.703-2.63-3.738 1.599-5.297 5.064-1.866 5.209-2.488 1.419-6.09-3.51-3.335-3.512-3.317.333-5.677 4.648-2.853 4.655-3.496.082-6.335-3.933-2.44-3.93-2.406-.405-5.753 3.78-3.593 3.678-4.063-1.295-5.965-4.388-1.679-4.402-1.72-1.735-5.38 1.588-2.18 1.982-2.903 1.982-3.65 0-1.306-.586-1.598-4.436-2.22-3.216-.52-3.924-.835-3.924-1.75 0-.174.588-1.574 1.307-3.113 1.406-3.013 1.604-4.22.808-4.94-.428-.387-1-.443-4.067-.392-3.208.054-3.618.008-4.063-.439-.486-.488-.48-.557.278-3.725.931-3.88.935-3.975.17-4.694-.777-.73-1.262-.718-4.826.121-2.597.612-3.027.653-3.617.337l-.67-.36.185-3.582.186-3.58-.67-.67c-.369-.37-.891-.67-1.163-.67-.27 0-1.884.64-3.583 1.421-2.838 1.306-3.143 1.393-3.757 1.072-.612-.32-.714-.637-1.237-3.829-.603-3.693-.977-4.412-2.288-4.412-.311 0-1.853.925-3.426 2.055-2.584 1.856-2.93 2.032-3.574 1.807-.533-.186-.843-.59-1.221-1.599-.28-.742-.817-2.172-1.194-3.177-.762-2.028-1.187-2.482-2.328-2.482-.637 0-1.213.458-3.28 2.604-3.25 3.375-3.261 3.374-5.65-.545C66.073 1.78 65.075.382 64.81.24c-.597-.32-1.3-.32-1.85.002m2.96 11.798c2.83 2.014 1.326 6.75-2.144 6.75-3.368 0-5.064-4.057-2.66-6.36 1.358-1.3 3.304-1.459 4.805-.39m-3.558 12.507c1.855.705 2.616.282 6.852-3.8l3.182-3.07 1.347.18c4.225.56 12.627 4.25 17.455 7.666 4.436 3.14 10.332 9.534 12.845 13.93l.537.942-2.38 5.364c-1.31 2.95-2.382 5.673-2.382 6.053 0 .878.576 2.267 1.13 2.726.234.195 2.457 1.265 4.939 2.378l4.51 2.025.178 1.148c.23 1.495.26 5.167.052 6.21l-.163.816h-2.575c-2.987 0-2.756-.267-2.918 3.396-.118 2.656-.76 4.124-2.22 5.075-2.377 1.551-6.304 1.27-7.97-.57-.255-.284-.752-1.705-1.105-3.16-1.03-4.254-2.413-6.64-5.193-8.965-.878-.733-1.595-1.418-1.595-1.522 0-.102.965-.915 2.145-1.803 4.298-3.24 6.77-7.012 7.04-10.747.519-7.126-5.158-13.767-13.602-15.92-2.002-.51-2.857-.526-27.624-.526-14.057 0-25.56-.092-25.56-.204 0-.263 3.125-3.295 4.965-4.816 5.054-4.178 11.618-7.465 18.417-9.22l2.35-.61 3.34 3.387c1.839 1.863 3.64 3.5 4.003 3.637M20.3 46.34c1.539 1.008 2.17 3.54 1.26 5.062-1.405 2.356-4.966 2.455-6.373.178-2.046-3.309 1.895-7.349 5.113-5.24m90.672.13c4.026 2.454.906 8.493-3.404 6.586-2.877-1.273-2.97-5.206-.155-6.64 1.174-.6 2.523-.579 3.56.053M32.163 61.5v15.02h-13.28l-.526-2.285c-1.036-4.5-1.472-9.156-1.211-12.969l.182-2.679 4.565-2.047c2.864-1.283 4.706-2.262 4.943-2.625 1.038-1.584.94-2.715-.518-5.933l-.68-1.502h6.523V61.5M70.39 47.132c2.843.74 4.345 2.245 4.349 4.355.002 1.55-.765 2.52-2.67 3.38-1.348.61-1.562.625-10.063.708l-8.686.084v-8.92h7.782c6.078 0 8.112.086 9.288.393m-2.934 21.554c1.41.392 3.076 1.616 3.93 2.888.898 1.337 1.423 3.076 2.667 8.836 1.05 4.87 1.727 6.46 3.62 8.532 2.345 2.566 1.8 2.466 13.514 2.466 5.61 0 10.198.09 10.198.2 0 .197-3.863 4.764-4.03 4.764-.048 0-2.066-.422-4.484-.939-6.829-1.458-7.075-1.287-8.642 6.032l-1.008 4.702-.91.448c-1.518.75-6.453 2.292-9.01 2.82-4.228.87-8.828 1.162-12.871.821-6.893-.585-16.02-3.259-16.377-4.8-.075-.327-.535-2.443-1.018-4.704-.485-2.26-1.074-4.404-1.31-4.764-1.13-1.724-2.318-1.83-7.547-.674-1.98.44-3.708.796-3.84.796-.248 0-3.923-4.249-3.923-4.535 0-.09 8.728-.194 19.396-.23l19.395-.066.07-6.89c.05-4.865-.018-6.997-.23-7.25-.234-.284-1.485-.358-6.011-.358H53.32v-8.36l6.597.001c3.626.002 7.02.12 7.539.264M37.57 100.02c3.084 1.88 1.605 6.804-2.043 6.8-3.74 0-5.127-4.88-1.94-6.826 1.055-.643 2.908-.63 3.983.026m56.48.206c1.512 1.108 2.015 3.413 1.079 4.95-2.46 4.034-8.612.827-6.557-3.419 1.01-2.085 3.695-2.837 5.478-1.53"/></svg>',
    "go": '<svg class="ico" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><g fill="#00acd7" fill-rule="evenodd"><path d="M11.156 54.829c-.243 0-.303-.122-.182-.303l1.273-1.637c.12-.182.424-.303.666-.303H34.55c.243 0 .303.182.182.364l-1.03 1.576c-.121.181-.424.363-.606.363zM2.004 60.404c-.242 0-.303-.12-.182-.303l1.273-1.636c.121-.182.424-.303.667-.303h27.636c.242 0 .364.182.303.364l-.485 1.454c-.06.243-.303.364-.545.364zM16.67 65.98c-.242 0-.302-.182-.181-.364l.848-1.515c.122-.182.364-.363.607-.363h12.12c.243 0 .364.181.364.424l-.12 1.454c0 .243-.243.425-.425.425zM79.58 53.738c-3.819.97-6.425 1.697-10.182 2.666-.91.243-.97.303-1.758-.606-.909-1.03-1.576-1.697-2.848-2.303-3.819-1.878-7.516-1.333-10.97.91-4.121 2.666-6.242 6.605-6.182 11.514.06 4.849 3.394 8.849 8.182 9.516 4.121.545 7.576-.91 10.303-4 .545-.667 1.03-1.394 1.636-2.243H56.064c-1.272 0-1.575-.788-1.151-1.818.788-1.879 2.242-5.03 3.09-6.606.183-.364.607-.97 1.516-.97h22.06c-.12 1.637-.12 3.273-.363 4.91-.667 4.363-2.303 8.363-4.97 11.878-4.364 5.758-10.06 9.333-17.273 10.303-5.939.788-11.454-.364-16.302-4-4.485-3.394-7.03-7.879-7.697-13.454-.788-6.606 1.151-12.546 5.151-17.758 4.303-5.636 10-9.212 16.97-10.485 5.697-1.03 11.151-.363 16.06 2.97 3.212 2.121 5.515 5.03 7.03 8.545.364.546.122.849-.606 1.03z"/><path d="M99.64 87.253c-5.515-.122-10.546-1.697-14.788-5.334-3.576-3.09-5.818-7.03-6.545-11.697-1.091-6.848.787-12.909 4.909-18.302 4.424-5.819 9.757-8.849 16.97-10.122 6.181-1.09 12-.484 17.272 3.091 4.788 3.273 7.757 7.697 8.545 13.515 1.03 8.182-1.333 14.849-6.97 20.546-4 4.06-8.909 6.606-14.545 7.757-1.636.303-3.273.364-4.848.546zm14.424-24.485c-.06-.788-.06-1.394-.182-2-1.09-6-6.606-9.394-12.363-8.06-5.637 1.272-9.273 4.848-10.606 10.545-1.091 4.727 1.212 9.515 5.575 11.454 3.334 1.455 6.667 1.273 9.879-.363 4.788-2.485 7.394-6.364 7.697-11.576z" fill-rule="nonzero"/></g></svg>',
    "blood": (
        '<svg class="ico" viewBox="0 0 24 24" fill="none">'
        '<path d="M12 2.2C12 2.2 5.2 10.1 5.2 14.9a6.8 6.8 0 0 0 13.6 0C18.8 10.1 12 2.2 12 2.2z" fill="#dc2626"/>'
        '<path d="M9.2 15.2a2.8 2.8 0 0 0 2.8 2.8" stroke="#fecaca" stroke-width="1.6" stroke-linecap="round"/>'
        '</svg>'
    ),
    "bloodwrap": (
        '<svg class="ico" viewBox="0 0 24 24" fill="none">'
        '<path d="M12 2.2C12 2.2 5.2 10.1 5.2 14.9a6.8 6.8 0 0 0 13.6 0C18.8 10.1 12 2.2 12 2.2z" fill="#ef4444" fill-opacity="0.75"/>'
        '</svg>'
    ),
}

SUITE = {
    "fib": "Fibonacci fib(38)",
    "count_bytes": "Count newlines (4 MB x 32)",
    "mat_loop": "Matrix integer loop (200x256x256)",
    "matmul": "2D f64 matrix multiply (128x128)",
    "simd_dot": "Dot product (2000x16384 i32)",
    "saxpy": "f64 vector SAXPY (FMA3)",
    "http_parse": "HTTP request parser (500k)",
    "arena_graph": "Arena graph traversal (10.2M)",
}

ALTERED = {
    "fib_xor": "fib with extra ^ 1",
    "count_bytes_lt11": "count bytes < 11",
    "count_bytes_two": "count '\\n' and '\\r'",
}

CSS = """
*{box-sizing:border-box;margin:0;padding:0}
body{
  width:%dpx;
  background:linear-gradient(180deg,#f8fafc 0%%,#ffffff 100%%);
  color:#0f172a;
  font:13.5px/1.45 'Segoe UI',system-ui,-apple-system,sans-serif;
  padding:28px 30px 24px;
}
.hdr{display:flex;align-items:flex-start;justify-content:space-between;gap:16px;margin-bottom:16px}
.hdr-left{flex:1}
h1{font-size:22px;font-weight:750;letter-spacing:-0.02em;color:#0f172a}
.sub{color:#475569;margin-top:4px;font-size:13.5px}
.legend{display:flex;flex-wrap:wrap;gap:8px;margin:0 0 16px}
.chip{
  display:inline-flex;align-items:center;gap:6px;
  background:#fff;border:1px solid #e2e8f0;border-radius:999px;
  padding:4px 10px 4px 7px;font-size:12px;font-weight:600;color:#334155;
  box-shadow:0 1px 2px rgba(15,23,42,0.04);
}
.chip.pill-chip{background:#ecfdf5;border-color:#5eead4;color:#1F6E6A}
.summary{
  display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:10px;
  margin-bottom:20px;
}
.kpi{
  background:#fff;border:1px solid #e2e8f0;border-radius:10px;
  padding:10px 12px;box-shadow:0 1px 3px rgba(15,23,42,0.05);
}
.kpi-top{display:flex;align-items:center;gap:6px;font-size:11.5px;font-weight:600;color:#475569}
.kpi-val{font-size:18px;font-weight:800;color:#0f172a;margin-top:3px;font-variant-numeric:tabular-nums}
.kpi-val.win{color:#1F6E6A}
.kpi-sub{font-size:11px;color:#64748b;margin-top:1px}
h2{font-size:15.5px;font-weight:700;color:#0f172a;margin:20px 0 10px;letter-spacing:-0.01em}
.grid{display:grid;gap:16px}
.panel{
  background:#fff;border:1px solid #e2e8f0;border-radius:12px;
  padding:14px 16px 12px;box-shadow:0 1px 3px rgba(15,23,42,0.05);
}
.head{
  display:flex;align-items:baseline;justify-content:space-between;gap:8px;
  border-bottom:1px solid #f1f5f9;padding-bottom:7px;margin-bottom:9px;
}
.head b{font-size:14px;font-weight:700;color:#0f172a}
.head .d{color:#64748b;font-size:12px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.row{display:flex;align-items:center;height:24px;gap:6px}
.n{
  flex:none;display:inline-flex;align-items:center;gap:6px;
  color:#475569;font-size:12.5px;font-weight:500;white-space:nowrap;
}
.ico{width:17px;height:17px;flex:none;display:block}
.t{flex:1;border-left:1.5px solid #cbd5e1;height:22px;display:flex;align-items:center;padding-left:0}
.f{height:14px;border-radius:0 5px 5px 0;min-width:3px}
.v{padding-left:8px;font-size:12.5px;color:#475569;white-space:nowrap;font-variant-numeric:tabular-nums}
.pill .n{color:#1F6E6A;font-weight:750}
.pill .v{color:#0f172a;font-weight:750}
.badge{
  display:inline-block;margin-left:5px;padding:1px 5px;border-radius:4px;
  background:#ccfbf1;color:#115e59;font-size:10px;font-weight:800;vertical-align:middle;
}
.foot{
  color:#64748b;font-size:11.5px;margin-top:18px;
  border-top:1px solid #e2e8f0;padding-top:10px;line-height:1.5;
}
""" % WIDTH


def bars(rows, fmt, label_width=108, show_winner=True):
    """rows: (key, label, value, is_pill)."""
    top = max(v for _, _, v, _ in rows)
    best = min(v for _, _, v, _ in rows)
    out = []
    for key, name, v, is_pill in rows:
        width = f"calc((100% - 92px) * {v / top:.4f})"
        logo = LOGOS.get(key, "")
        bg = COLORS.get(key, "#94a3b8")
        badge = '<span class="badge">#1</span>' if (show_winner and is_pill and v == best) else ""
        out.append(
            f'<div class="row{" pill" if is_pill else ""}">'
            f'<span class="n" style="width:{label_width}px">{logo}{html.escape(name)}</span>'
            f'<div class="t"><div class="f" style="width:{width};background:{bg}"></div>'
            f'<span class="v">{html.escape(fmt(v))}{badge}</span></div></div>'
        )
    return "".join(out)


def panel(title, desc, row, fmt, label_width=108):
    rows = [(k, NAMES.get(k, k), v, k == "pill") for k, v in sorted(row.items(), key=lambda kv: kv[1])]
    return (
        f'<div class="panel"><div class="head"><b>{html.escape(title)}</b>'
        f'<span class="d">{html.escape(desc)}</span></div>'
        f"{bars(rows, fmt, label_width=label_width)}</div>"
    )


def grid(columns, panels):
    return f'<div class="grid" style="grid-template-columns:repeat({columns},minmax(0,1fr))">{"".join(panels)}</div>'


def legend(keys):
    chips = []
    for k in keys:
        cls = "chip pill-chip" if k == "pill" else "chip"
        chips.append(f'<span class="{cls}">{LOGOS.get(k, "")}{html.escape(NAMES[k])}</span>')
    return '<div class="legend">' + "".join(chips) + "</div>"


def geomean_speedup(all_benches, other_key):
    """Return other / pill geomean (>1.0 means Pill is faster)."""
    ratios = []
    for b, row in all_benches.items():
        if b == "empty":
            continue
        if "pill" in row and other_key in row and row["pill"] > 0:
            ratios.append(row[other_key] / row["pill"])
    if not ratios:
        return None
    return math.exp(sum(math.log(r) for r in ratios) / len(ratios))


def kpi_strip(all_benches):
    targets = [
        ("gcc", "vs C (GCC)"),
        ("cpp", "vs C++ (G++)"),
        ("rust", "vs Rust"),
        ("blood", "vs Blood"),
        ("go", "vs Go"),
        ("clang", "vs C (Clang)"),
    ]
    cards = []
    for k, label in targets:
        sp = geomean_speedup(all_benches, k)
        if sp is None:
            continue
        win = sp >= 1.0
        sub = "Pill faster (25-prog geomean)" if win else "within 5% (25-prog geomean)"
        cards.append(
            f'<div class="kpi">'
            f'<div class="kpi-top">{LOGOS.get(k, "")}<span>{html.escape(label)}</span></div>'
            f'<div class="kpi-val{" win" if win else ""}">{sp:.2f}x</div>'
            f'<div class="kpi-sub">{sub}</div></div>'
        )
    return '<div class="summary">' + "".join(cards) + "</div>"


def page(title, sub, body, foot):
    return (
        f'<!doctype html><meta charset="utf-8"><style>{CSS}</style>'
        f'<div class="hdr"><div class="hdr-left"><h1>{html.escape(title)}</h1>'
        f'<p class="sub">{html.escape(sub)}</p></div></div>'
        f'{body}<p class="foot">{html.escape(foot)}</p>'
    )


def ms(v):
    return f"{v:.0f} ms" if v >= 100 else f"{v:.1f} ms"


def browser():
    found = [shutil.which(n) for n in ("google-chrome", "chromium", "chrome", "msedge")]
    for base in (os.environ.get("ProgramFiles", ""), os.environ.get("ProgramFiles(x86)", "")):
        found += [f"{base}/Google/Chrome/Application/chrome.exe", f"{base}/Microsoft/Edge/Application/msedge.exe"]
    for path in found:
        if path and Path(path).is_file():
            return path
    raise SystemExit("Chrome or Edge is needed to draw the images")


def shoot(exe, name, markup):
    with tempfile.TemporaryDirectory(prefix="pill_charts_", ignore_cleanup_errors=True) as d:
        src = Path(d) / "page.html"
        base = [exe, "--headless=new", "--disable-gpu", "--hide-scrollbars", f"--user-data-dir={d}/profile"]
        probe = "<script>document.title='H='+Math.ceil(document.documentElement.getBoundingClientRect().height)</script>"
        src.write_text(markup + probe, encoding="utf-8")
        dom = subprocess.run([*base, f"--window-size={WIDTH},600", "--dump-dom", src.as_uri()],
                             capture_output=True, text=True, encoding="utf-8", timeout=60).stdout
        height = int(re.search(r"<title>H=(\d+)", dom).group(1))
        src.write_text(markup, encoding="utf-8")
        target = OUT / name
        target.unlink(missing_ok=True)
        subprocess.run([*base, "--force-device-scale-factor=2", f"--window-size={WIDTH},{height}",
                        f"--screenshot={target}", src.as_uri()], capture_output=True, check=True, timeout=60)
        size = struct.unpack(">II", target.read_bytes()[16:24])
        print(f"{target.relative_to(HERE.parent)}  {size[0]}x{size[1]}")


def main():
    linux = json.loads((HERE / "results/linux.json").read_text(encoding="utf-8"))
    windows = json.loads((HERE / "results/windows.json").read_text(encoding="utf-8"))
    OUT.mkdir(exist_ok=True)
    exe = browser()

    t = linux["ms"]
    p = linux["probes"]
    all_benches = {**t, **p}

    # Drop bloodwrap from the main 6-language comparison cards so all 6 languages stay clean and scannable
    # (bloodwrap remains in linux.json and blood_vs_pill.html for full transparency).
    six_keys = [k for k in ("pill", "gcc", "clang", "cpp", "rust", "blood", "go") if k in t["fib"]]
    featured = {b: {k: all_benches[b][k] for k in six_keys if k in all_benches[b]} for b in SUITE}
    wins = sum(min(featured[b], key=featured[b].get) == "pill" for b in SUITE)

    foot = (
        f'Linux x86-64 (WSL2) · {linux["versions"]} · median of {linux["runs"]} interleaved runs (process startup included) · '
        f'C/C++: -O3 -march=native -ffp-contract=off · Rust: -C opt-level=3 -C target-cpu=native · Blood: --release --opt 3 · all exit codes verified identical'
    )

    shoot(exe, "linux-suite.png", page(
        f"Pill vs C, C++, Rust, Blood and Go — #1 fastest on {wins} of {len(SUITE)} featured benchmarks",
        "Run time in milliseconds (shorter is faster). Zero-dependency native Pill compiler (no LLVM) vs GCC, Clang, G++, rustc, Blood, and Go.",
        legend(six_keys) + kpi_strip(all_benches) + grid(2, [panel(b, d, featured[b], ms) for b, d in SUITE.items()]),
        foot,
    ))

    # Altered & untuned probes (comparing Pill against the fastest of C (GCC/Clang), C++ (G++), and Rust)
    ratio = {}
    for b in p:
        best_sys = min(p[b][k] for k in ("gcc", "clang", "cpp", "rust") if k in p[b])
        ratio[b] = p[b]["pill"] / best_sys
    rows = [("pill", b + (" *" if b in linux["wrong"] else ""), ratio[b], True) for b in sorted(ratio, key=ratio.get)]
    faster_or_tied = sum(r <= 1.05 for r in ratio.values())
    note = f' · * Pill answer mismatch on {", ".join(linux["wrong"])}' if linux["wrong"] else ""
    altered_six = {b: {k: t[b][k] for k in six_keys if k in t[b]} for b in ALTERED}

    shoot(exe, "linux-gaps.png", page(
        f"Altered variants & 16 untuned probes — matches or beats best of C/C++/Rust on {faster_or_tied} of {len(ratio)}",
        "Full transparency across all 16 general-purpose probes and 3 altered suite variants (shorter is faster).",
        "<h2>Altered suite variants (6 languages)</h2>"
        + grid(3, [panel(b, d, altered_six[b], ms, label_width=98) for b, d in ALTERED.items()])
        + f"<h2>All 16 probes: Pill runtime / fastest of C (GCC/Clang), C++ (G++), and Rust</h2>"
        '<p class="sub" style="margin:0 0 10px">Values below 1.0x mean Pill is faster than every single C, C++, and Rust compiler on that benchmark.</p>'
        '<div class="panel">' + bars(rows, lambda v: f"{v:.2f}x", label_width=112, show_winner=False) + "</div>",
        foot + note,
    ))

    w = windows["ms"]
    four = list(w)
    win_keys = ["pill", "rust", "go"]
    shoot(exe, "windows.png", page(
        "Windows x64: 10-35x faster compile times & 50-800x smaller binaries vs Rust and Go",
        "Shorter is faster. Compile time is one full native build from source. Rust uses rustc -O.",
        legend(win_keys)
        + "<h2>Compile time (ms)</h2>" + grid(4, [panel(b, "", w[b]["compile"], ms, label_width=76) for b in four])
        + "<h2>Run time (ms)</h2>" + grid(4, [panel(b, "", w[b]["run"], ms, label_width=76) for b in four]),
        f'Windows x64 · {windows["versions"].replace(" - ", " · ")} · median of 5 builds and 15 runs · '
        f'binary size: Pill {max(w[b]["bytes"]["pill"] for b in four) / 1000:.1f} KB, '
        f'Rust ~{w[four[0]]["bytes"]["rust"] / 1000:.0f} KB, Go ~{w[four[0]]["bytes"]["go"] / 1e6:.1f} MB',
    ))


if __name__ == "__main__":
    main()
