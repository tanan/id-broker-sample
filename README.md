# 認証基盤コンポーネントの役割一覧

## Client UI

### 役割

* ユーザーからの入力をID Broker にリクエストする
* 画面表示
* ルーティング制御
* フォーム送信
* 認証状態に応じたUI制御
*　React Router v7 (SPA)
* ログイン、ログアウト、アプリ機能のUIを持つ

## ID Broker

### 役割

* テナント判定（emailドメイン等）
* 認証方式の振り分け（External IdP / Kratos）
* invited / active 状態管理
* External IdPと内部IDの紐付け管理
* Hydraへの subject 決定

### 責務

* `user_id (ULID)` の生成と管理
* `tenant_id` の解決
* `external_sub` と `user_id` のマッピング
* 初回ログイン時のステータス更新（invited → active）
* RBAC判定に必要なコンテキスト供給

### やらないこと

* パスワード管理
* OAuth2トークン発行
* 実際のリソースアクセス制御

---

## Broker DB

### 役割

* SaaSの論理ユーザー管理
* テナント境界管理
* 認証プロバイダーマッピング管理

### 主なテーブル例

* `tenants`
* `users`
* `kratos_user_mapping`
* `external_idp_mapping`
* `user_roles`

### 保存するIDの種類

* `user_id (ULID)` ← 主キー（論理ユーザー）
* `kratos_user_id`
* `external_sub`
* `tenant_id`

---

## Ory Kratos

### 役割

* Identity管理
* パスワード認証
* MFA（OTP / WebAuthn）
* セッション管理

### 管理する情報

* email
* credential（password / passkey）
* identity traits
* `kratos_user_id`

### やらないこと

* テナント管理
* RBAC
* OAuth2トークン発行
* subject設計

Kratosは「ユーザーの本人確認」までが責務。

---

## Ory Hydra

### 役割

* OAuth2 / OIDC Provider
* Authorization Code Flow処理
* access_token / id_token 発行
* token introspection

### Brokerとの関係

* login_challenge をBrokerへ委譲
* consent_challenge をBrokerへ委譲
* subject = `user_id`

### やらないこと

* 認証処理そのもの
* テナント管理
* RBAC管理

Hydraは「トークン発行専用エンジン」。

---

## External IdP

例：

* Azure AD
* Google Workspace
* Okta

### 役割

* 外部組織アカウント認証
* id_token / assertion 発行
* `external_sub` 提供

### Brokerとの関係

* callbackでトークン受信
* sub / email を抽出
* Broker DBに紐付け

External IdPは「組織側の認証基盤」。

---

## Resource Server（API）

### 役割

* アプリケーションAPI提供
* トークン検証（Hydra introspection）
* 認可処理（RBAC / ABAC）

### 処理フロー

1. access_token受信
2. Hydraに introspection
3. sub = `user_id`取得
4. tenant_id取得
5. 権限判定

### やらないこと

* 認証
* ユーザー作成
* テナント判定

---

# IDの責務分離まとめ

| ID種類           | 管理主体         | 用途                  |
| -------------- | ------------ | ------------------- |
| user_id (ULID) | Broker       | SaaS内部の論理ユーザーID     |
| kratos_user_id | Kratos       | Identity識別          |
| external_sub   | External IdP | 外部ユーザー識別            |
| subject        | Hydra        | トークン内識別子（= user_id） |

---

# 設計思想まとめ

* 認証（Authentication） → Kratos / External IdP
* トークン発行（Authorization Protocol） → Hydra
* テナント管理 → Broker
* 認可（Authorization Logic） → Resource Server
* IDの正規化 → Brokerが中心

---
