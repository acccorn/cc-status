import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:fluent_ui/fluent_ui.dart';

void main() => runApp(FluentApp(
      title: 'CC Status',
      debugShowCheckedModeBanner: false,
      theme: FluentThemeData(brightness: Brightness.dark, accentColor: Colors.blue),
      home: const Home(),
    ));

class Home extends StatefulWidget {
  const Home({super.key});

  @override
  State<Home> createState() => _HomeState();
}

class _HomeState extends State<Home> {
  Uri? base;
  Process? core;
  Timer? timer;
  Map<String, dynamic> conf = {};
  Map<String, dynamic>? card;
  String status = '起動中';
  int page = 0;

  @override
  void initState() {
    super.initState();
    start();
  }

  Future<void> start() async {
    final dir = File(Platform.resolvedExecutable).parent.path;
    core = await Process.start('$dir\\cc-core.exe', [], environment: {'CC_PRINT': '1'});
    final line = await core!.stdout.transform(utf8.decoder).transform(const LineSplitter()).first;
    base = Uri.parse(line);
    timer = Timer.periodic(const Duration(seconds: 1), (_) => call('/state'));
  }

  @override
  void dispose() {
    timer?.cancel();
    core?.kill();
    super.dispose();
  }

  Future<void> call(String path, [Map<String, String>? query]) async {
    if (base == null) return;
    final url = base!.replace(path: path, queryParameters: {...base!.queryParameters, ...?query});
    final client = HttpClient();
    try {
      final req = query == null ? await client.getUrl(url) : await client.postUrl(url);
      final res = await req.close();
      final data = jsonDecode(await res.transform(utf8.decoder).join());
      if (!mounted) return;
      setState(() {
        conf = data['conf'];
        card = data['card'];
        status = data['status'];
      });
    } catch (_) {
      if (mounted) setState(() => status = 'エラー');
    } finally {
      client.close();
    }
  }

  void set(String k, String v) => call('/set', {'k': k, 'v': v});

  Widget row(IconData icon, String title, Widget control) => Card(
        margin: const EdgeInsets.only(bottom: 4),
        child: Row(children: [
          Icon(icon, size: 20),
          const SizedBox(width: 16),
          Expanded(child: Text(title)),
          SizedBox(width: 240, child: Align(alignment: Alignment.centerRight, child: control)),
        ]),
      );

  Widget combo(String k, Map<String, String> items) => ComboBox<String>(
        isExpanded: true,
        value: items.containsKey(conf[k] ?? '') ? conf[k] ?? '' : null,
        items: [for (final e in items.entries) ComboBoxItem(value: e.key, child: Text(e.value))],
        onChanged: (v) => set(k, v!),
      );

  Widget field(String k) => Field(key: ValueKey('$k${conf[k]}'), value: conf[k] ?? '', onDone: (v) => set(k, v));

  Map<String, String> same(List<String> l) => {for (final s in l) s: s};

  @override
  Widget build(BuildContext context) {
    final image = card?['assets']?['large_image'] as String?;
    return NavigationView(
      pane: NavigationPane(
        selected: page,
        onChanged: (i) => setState(() => page = i),
        items: [
          PaneItem(
            icon: const Icon(FluentIcons.home),
            title: const Text('ホーム'),
            body: ScaffoldPage.scrollable(header: const PageHeader(title: Text('ホーム')), children: [
              Row(children: [
                if (image != null) Image.network(image, width: 96, height: 96),
                const SizedBox(width: 16),
                Expanded(
                  child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                    Text('Claude Code', style: FluentTheme.of(context).typography.subtitle),
                    Text(card?['details'] ?? '停止中'),
                    Text(card?['state'] ?? ''),
                    Text(status),
                  ]),
                ),
                card == null
                    ? FilledButton(onPressed: () => set('start', ''), child: const Text('開始'))
                    : Button(onPressed: () => set('stop', ''), child: const Text('停止')),
              ]),
              const SizedBox(height: 24),
              row(FluentIcons.robot, 'モデル', combo('model', same(['Fable 5.2', 'Opus 5.6', 'Sonnet 5.6', 'Haiku 5.5']))),
              row(FluentIcons.speed_high, '思考量', combo('effort', same(['Low', 'Medium', 'High', 'Extra', 'Max']))),
              row(FluentIcons.status_circle_ring, '状態', combo('status', {'': '自動', 'working': 'Working', 'thinking': 'Thinking', 'idle': 'Idle', 'notification': 'Waiting'})),
              row(FluentIcons.folder, 'プロジェクト', field('project')),
              row(FluentIcons.shield, 'プライバシーモード', ToggleSwitch(checked: conf['private'] == 'true', onChanged: (v) => set('private', '$v'))),
            ]),
          ),
          PaneItem(
            icon: const Icon(FluentIcons.settings),
            title: const Text('詳細設定'),
            body: ScaffoldPage.scrollable(header: const PageHeader(title: Text('詳細設定')), children: [
              row(FluentIcons.number_field, 'トークン', field('token')),
              row(FluentIcons.clock, '経過時間（時間）', field('hours')),
              row(FluentIcons.photo2, '画像URL', field('image')),
              row(FluentIcons.link, 'GitHub URL', field('github')),
              row(FluentIcons.permissions, 'Application ID', field('id')),
            ]),
          ),
        ],
      ),
    );
  }
}

class Field extends StatefulWidget {
  const Field({super.key, required this.value, required this.onDone});

  final String value;
  final ValueChanged<String> onDone;

  @override
  State<Field> createState() => _FieldState();
}

class _FieldState extends State<Field> {
  late final text = TextEditingController(text: widget.value);

  @override
  void dispose() {
    text.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => TextBox(controller: text, onSubmitted: widget.onDone);
}
