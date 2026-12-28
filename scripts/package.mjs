import { spawn } from 'node:child_process';
import { createInterface } from 'node:readline/promises';
import { stdin, stdout } from 'node:process';
import { fileURLToPath } from 'node:url';

const choices = {
  mac: { label: 'macOS（Apple Silicon + Intel）', targets: 'darwin/arm64,darwin/amd64' },
  windows: { label: 'Windows x64', targets: 'windows/amd64' },
  all: { label: '全部平台', targets: 'darwin/arm64,darwin/amd64,windows/amd64' },
};

async function main() {
  const args = process.argv.slice(2);
  if (args.length === 1 && ['--help', '-h'].includes(args[0])) {
    console.log('用法：npm run package [-- mac|windows|all]\n不传平台时显示选择菜单。\n也可使用 npm run package:mac / package:windows / package:all。');
    return;
  }
  if (args.length > 1) throw new Error('只能指定一个平台：mac、windows 或 all。');
  let choice = args[0];
  if (!choice) {
    const prompt = createInterface({ input: stdin, output: stdout });
    try {
      console.log('选择打包平台：\n  1. macOS（Apple Silicon + Intel）\n  2. Windows x64\n  3. 全部平台');
      choice = (await prompt.question('请输入 1 / 2 / 3（Ctrl+C 取消）：')).trim();
    } finally {
      prompt.close();
    }
    choice = { '1': 'mac', '2': 'windows', '3': 'all' }[choice] ?? choice;
  }
  const selected = choices[choice];
  if (!Object.hasOwn(choices, choice)) throw new Error('无效选择，请输入 1 / 2 / 3 或 mac / windows / all。');
  console.log(`开始打包：${selected.label}`);
  const root = fileURLToPath(new URL('../', import.meta.url));
  const child = spawn('go', ['run', './scripts/package.go', '-root', root, '-targets', selected.targets], {
    cwd: root,
    stdio: 'inherit',
  });
  await new Promise((resolve, reject) => {
    child.once('error', reject);
    child.once('exit', (code, signal) => {
      if (signal) reject(new Error(`打包被信号 ${signal} 中断。`));
      else if (code !== 0) reject(new Error(`打包失败，退出码：${code}`));
      else resolve();
    });
  });
}

main().catch((error) => {
  console.error(error.message);
  process.exitCode = 1;
});
