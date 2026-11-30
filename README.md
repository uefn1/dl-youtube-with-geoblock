# dl-youtube-with-geoblock

GitHub Actions で YouTube 動画をダウンロードし、Release にアップロードするワークフローです。  
地理制限（特に**ブラジル限定**）の動画をダウンロードすることを主な目的としています。

## 使い方

1. Actions タブ → **Download YouTube & Release** → **Run workflow**
2. `video_url` に YouTube の URL を入力
3. （重要）ブラジル限定動画の場合は `proxy_url` に**ブラジル出口のプロキシ**を指定

### proxy_url の例
```
socks5://user:pass@br-residential-proxy.example.com:1080
http://user:pass@br-proxy.example.com:8080
```

空欄の場合は Cloudflare WARP（SOCKS5）を自動で起動しますが、**WARP は出口国を指定できない**ため、ブラジル限定動画ではほぼ確実に失敗します。

## ブラジル限定動画について

エラーメッセージ:
```
This video is available in Brazil.
You might want to use a VPN or a proxy server (with --proxy) to workaround.
```

このエラーが出る場合は、**実際のブラジルIPを持つプロキシ**が必要です。  
無料の公開プロキシは YouTube にブロックされやすいので、住宅用（residential）プロキシや自前のブラジルVPSを推奨します。

## 主な機能

- yt-dlp + PO Token (bgutil) + EJS + chrome impersonate
- 最高画質で取得 → mp4 にマージ
- 1.9 GiB 超の場合は時間ベースで MKV に分割（再エンコードなし）
- GitHub Release に自動アップロード
- カスタムプロキシ対応 + 出口IP/国の確認ログ

## 注意

- GitHub Actions のランナーは主に米国にあるため、WARP だけではブラジル制限を突破できません。
- プロキシはワークフロー入力で渡すか、必要に応じて Secrets に保存して使ってください。
