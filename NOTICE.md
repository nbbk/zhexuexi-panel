# 第三方数据来源声明

面板 IP 城市定位使用以下离线数据库，全部在本地查询，
不向第三方发送用户 IP。

## ip2region

- 文件：`panel/ip2region_v4.xdb`（嵌入二进制）
- 来源：https://github.com/lionsoul2014/ip2region （data/ip2region_v4.xdb，2026-11-24 版）
- 许可：Apache License 2.0 或 MIT（双许可）
- 更新：下载新版 `ip2region_v4.xdb` 放进面板数据目录
  （与 config.json 同目录）后重启面板，即覆盖内置库。

## 纯真 IP 数据库（qqwry）社区版

- 文件：`panel/qqwry_loc.gz`（由 qqwry.dat 只保留位置段
  压缩生成后嵌入，运营商字段不取自本库）
- 来源：纯真网络（cz88.net）社区版 IP 数据库，
  社区同步仓库 https://github.com/metowolf/qqwry.dat
  的 20261209 版 qqwry.dat
- 许可：纯真社区版免费使用、注明来源；商业用途请向
  纯真网络取得商业授权。
- 更新：下载新版 `qqwry.dat` 放进面板数据目录（与
  config.json 同目录）后重启面板，即覆盖内置库；
  外部库损坏自动回退内置库。

## realm

- 用途：中转机纯 TCP/UDP 转发二进制，由中转一键安装
  （install.sh）下载安装到 `/usr/local/bin/realm`。
- 版本：锁定 v2.9.6，安装包镜像在本仓库 Release 分发，
  下载后按写死哈希表校验 SHA256。
- 来源：https://github.com/zhboner/realm
- 许可：MIT License，Copyright (c) 2020 zhboner；
  镜像包附带许可全文文件。
