# Peering with ourside.example.com from INN

*Operator: replace `ourside.example.com` with your Path identity and host name, `theirside.example.com` with the INN site's, and the groups with those you agreed on. Delete the direction you are not setting up, and send this to the INN site's administrator. The steps for your side are in [chapter 8 of the handbook](../../handbook/08-peers.md#peering-with-inn).*

---

We run gonn at `ourside.example.com`. gonn exchanges articles with its peers only over TLS, and `innd` and `innfeed` have none for feeds, so stunnel on your INN host carries both directions:

```text
ourside.example.com (gonn)                theirside.example.com (INN)
┌─────────────────────┐                   ┌─────────────────────────────────────────────┐
│ transit :563 ◄──────┼────── TLS ────────┼── stunnel [innfeed-to-gonn] ◄── innfeed     │
│                     │                   │     127.0.0.1:10563                         │
│ outbound ───────────┼────── TLS ────────┼─► stunnel [gonn-to-innd] :563 ──► innd :119 │
└─────────────────────┘                   └─────────────────────────────────────────────┘
```

The steps assume Debian's or Ubuntu's packages `inn2` and `stunnel4`: INN's files in `/etc/news/`, its programs in `/usr/lib/news/bin/`, its logs in `/var/log/news/`. An INN built from source has them under `/usr/local/news/`. Run them as root.

## Names

Our Path identity is `ourside.example.com`; use it as the site name in `newsfeeds` and the peer name in `innfeed.conf`. We name you after your `pathhost` in `/etc/news/inn.conf`; tell us if it is not `theirside.example.com`.

## 1. Set up stunnel

1. Install it:

   ```sh
   apt install stunnel4
   ```

2. Get a certificate for `theirside.example.com` from Let's Encrypt, if you have none, for example:

   ```sh
   certbot certonly --standalone -d theirside.example.com
   ```

   The standalone method needs port 80 free; use `--webroot` or a DNS plugin if a web server runs on the host.

3. Write `/etc/stunnel/gonn.conf`:

   ```ini
   ; Tunnels between INN and the gonn site ourside.example.com.
   ; systemd starts stunnel and expects it to stay in the foreground.
   foreground = yes
   pid =

   ; innfeed -> gonn's transit service, with ourside's certificate checked
   [innfeed-to-gonn]
   client = yes
   accept = 127.0.0.1:10563
   connect = ourside.example.com:563
   verifyChain = yes
   CAfile = /etc/ssl/certs/ca-certificates.crt
   checkHost = ourside.example.com

   ; gonn -> innd
   [gonn-to-innd]
   accept = 563
   connect = 127.0.0.1:119
   cert = /etc/letsencrypt/live/theirside.example.com/fullchain.pem
   key = /etc/letsencrypt/live/theirside.example.com/privkey.pem
   ```

   `[innfeed-to-gonn]` is for "You feed us", `[gonn-to-innd]` for "We feed you". If `nnrpd` already serves readers with TLS on port 563, give `[gonn-to-innd]` another port, such as `1563`, and tell us. If `innd` listens only on one address (`bindaddress` in `inn.conf`), connect to that address instead of `127.0.0.1`.

4. Start it, now and at every boot:

   ```sh
   systemctl enable --now stunnel@gonn
   ```

   Its log is in `journalctl -u stunnel@gonn`.

5. Restart it after each renewal of the certificate. Create `/etc/letsencrypt/renewal-hooks/deploy/stunnel-gonn`:

   ```sh
   #!/bin/sh
   systemctl restart stunnel@gonn
   ```

   ```sh
   chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/stunnel-gonn
   ```

6. For "We feed you", let us in on port 563, for example with nftables:

   ```sh
   nft add rule inet filter input ip saddr <our address> tcp dport 563 accept
   ```

7. Check the tunnel to us:

   ```console
   $ printf 'QUIT\r\n' | nc 127.0.0.1 10563
   201 gonn transit ready
   205 Connection closing
   ```

   If nothing comes back, `journalctl -u stunnel@gonn` names the reason, such as a failed check of our certificate.

## 2. You feed us

We send you a username and, by another channel, a password.

1. Add us to `/etc/news/newsfeeds`:

   ```text
   ourside.example.com:comp.*,sci.*,local.test:Tm:innfeed!
   ```

   It needs an `innfeed!` entry, which most installations have. Keep yours; add this one only if there is none:

   ```text
   innfeed!:!*:Tc,Wnm*:/usr/lib/news/bin/innfeed
   ```

2. Add us to `/etc/news/innfeed.conf`, pointing at the tunnel:

   ```text
   peer ourside.example.com {
       ip-name: 127.0.0.1
       port-number: 10563
       username: <the username we sent>
       password: "<the password we sent>"
   }
   ```

3. Check the files and load them:

   ```sh
   inncheck
   ctlinnd reload newsfeeds 'add ourside.example.com'
   ctlinnd flush innfeed!
   ```

4. Post an article to `local.test` and tell us; we check that it arrived. `/var/log/news/innfeed.status` shows the peer `ourside.example.com` and its connection.

## 3. We feed you

1. Add us to `/etc/news/incoming.conf`. Everything that comes through the tunnel comes from `127.0.0.1`:

   ```text
   peer ourside {
       hostname: "127.0.0.1"
       password: "<a password you make>"
       patterns: "comp.*,sci.*,local.test"
   }
   ```

   Make the password with `pwgen -s 32 1`.

2. Load it:

   ```sh
   inncheck
   ctlinnd reload incoming.conf 'add ourside.example.com'
   ```

3. Send us: the port of `[gonn-to-innd]` (563, unless you chose another), and the password by another channel than the rest. We log in as `ourside`; innd takes any username with the right password.

4. We post an article to `local.test` and tell you; check that it arrived. `grep ourside /var/log/news/news.notice` shows our connections.

Anything else that connects to `innd` from `127.0.0.1` is taken for us too, so newsreaders on your host should connect to its host name, not to `localhost`.

## When it does not work

| What you see | Where to look |
|---|---|
| The check in step 1.7 gives nothing | `journalctl -u stunnel@gonn`: a failed check of our certificate, or no connection to `ourside.example.com:563` |
| innfeed does not connect, or its login is refused | innfeed's messages in `/var/log/news/news.notice` and `news.err`; check the username and password in `innfeed.conf` |
| We cannot connect to you | `systemctl status stunnel@gonn`, and the firewall for port 563 |
| We are refused with `481` | The password in `incoming.conf`, and that its `hostname` is `127.0.0.1`; innd logs the refusal in `news.notice` |

A few differences between gonn and INN show up in `Path` and in what each refuses. They do not mean the feed is broken; [chapter 8](../../handbook/08-peers.md#what-the-two-do-differently) lists them.
