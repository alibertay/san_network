# SAN Network işlevsel test raporu

22 Aralık 2026 · `main` · `086cf636880a87b08b8d95907a9da61fd59e19c9`

**Karar — Yerel geliştirme ve testler sürdürülebilir. Herkese açık devnet için önce SANVM'deki atama hatasını düzeltip kabul testlerini yeniden çalıştırmayı öneriyorum.** On düğüm aynı sonucu üretebildi, fakat her iki SANVM uygulaması da aynı PENA ifadesini yanlış değerlendirdi. Düğümlerin uzlaşması, kontratın beklenen sonucu verdiğini tek başına göstermiyor.

## Sonuçlar

| Deneme | Sonuç | Gözlem |
|---|---|---|
| Go 1.26.0, Windows ve WSL Ubuntu 26.04 | Geçti | İki ortamda `go test ./... -count=1`. Windows'ta derleme, `go vet` ve `gofmt` temiz. |
| Go, 3 düğümlü uçtan uca test | 6/6 iki ortamda | Keşif, transfer, SANRC20, anahtar-değer kontratı, stake 0 → 100 → 70 SAN ve faucet. |
| Go, 10 düğümlü başlangıç | İki ortamda geçti | Windows 9,9 sn, WSL 5,4 sn. Bu kontrolün sınırları aşağıda. |
| Ek 10 düğümlü SANRC721 testi | Ağ eşitlendi, fonksiyon sonucu hatalı | Tek aktif doğrulayıcı, dokuz katılımcı. Bir katılımcı transfer boyunca çevrimdışıydı. |
| Windows, 3 düğümlü kısa süreli test | Geçti | 100 tur, kurulum dâhil 107 işlem gönderimi. Son örnekte yükseklik ve kesinleşme farkı sıfır. |
| Windows, 5 düğüm, 120 sn | Araç geçti, kapsam yetersiz | 120/120 etkinlik kabul edildi. Toplam 11 işlem gönderildi. 5. turdan 120. tura kadar sayaç artmadı. |
| Windows, `sandevnetcheck --strict` | 14 geçti, 1 atlandı | GCC bulunmadığı için LMDB atlandı. Çıkış kodu 1, ekrandaki sonuç PASS. |
| WSL, `sandevnetcheck --strict` | 13 geçti, 2 başarısız | Aynı kurulum hatası hem durum kökü hem bellek kontrolünü durdurdu. |
| WSL, LMDB ve Go yarış algılayıcısı | Geçti | Ledger ve store testleri, süreç zorla kapatıldığında tutarlılık, netnode/ledger/api/sdk için `-race`. |
| Go ve Python arasında canlı iletişim | 4 üst düzey test geçti | Üç alt senaryo atlandı. Eski protokole izin veren test profili kullanıldı. |
| Python 3.13.1, Windows | 99/100 | Tek hata POSIX dosya izni beklentisi. Ruff ve mypy geçti. |

## 1. Yüksek öncelik — PENA'da bir olay kaydı atamanın hedefini değiştiriyor

Aşağıdaki kontratı iki sanal makinede de derleyip yeni bir durumda `g()` çağırdım.

```pena
function f() {
  print("ready")
  return 7
}
function g() {
  x = f()
  return x
}
```

| Durum | `g()` | Saklanan veri |
|---|---:|---|
| Yukarıdaki kod | 0 | `{"ready": 7}` |
| Sadece `print` satırı çıkarıldı | 7 | `{"x": 7}` |

Derleyici önce hedef adı yığına koyuyor. İç fonksiyonun `PRINT` komutu değeri yığında bırakıyor. Dönüşte bu değer temizlenmediği için `SET`, anahtar olarak olay metnini alıyor. Go ve Python aynı hatayı paylaşıyor. Bu yüzden iki sürümün çıktısını birbirine karşı sınayan testler tek başına yeterli olmuyor.

**SANRC721 üzerinde etkisi.** Örnekte `_transfer` önce `TRANSFER_OK` yazdırıp ardından 1 döndürüyor. `transferFrom` bunu `result` değişkenine atarken 0 okuyor. Her iki VM'de de aktarım gerçekleşti, yeni sahip doğruydu ve fonksiyon 0 döndürdü. Canlı ağda salt okunur önizleme de 0 döndü ve sahip değişmedi. Ardından gönderilen gerçek işlemin makbuzu `success`, olay kaydı `TRANSFER_OK`, tüketim 737 gas oldu. Makbuz, fonksiyonun sayısal dönüş değerini içermiyor.

**Öneri.** Üst düzey PENA `print` ifadesinin yığında artık değer bırakmamasını sağlayın. Fonksiyonların dönüşte yalnızca tanımlı sonucu bırakmasını sınayın. Özellikle iç içe çağrı, arka arkaya iki olay, atama ve SANRC721 örneğinde hem dönüşü hem saklanan veriyi doğrulayın. Derlenmiş kod, gas veya önceki blokların sonucunu etkileyen değişiklikleri sürümlendirip geçmiş bloklarla tekrar yürütme testi yapın.

İlgili kod — [PENA derleyicisi](../internal/sanvm/parser.go#L490), [PRINT](../internal/sanvm/vm.go#L477), [SET](../internal/sanvm/vm.go#L710), [RET](../internal/sanvm/vm.go#L976), [Python VM](../SANVM/VM.py#L259), [SANRC721](../PENA/examples/SANRC721/SANRC721.pena#L130), [makbuz üretimi](../internal/netnode/node_state.go#L1015).

## 2. Yüksek öncelik — Uzun süreli testte beklenen işlem çeşitliliği yok

`sansoak` ilk iki turda sırasıyla SAN ve SANRC20 transferi seçiyor. Sonraki turlarda seçim için `(1103515245 × durum + 12345) mod seçenek_sayısı` kullanılıyor. Çarpan hem 5'e hem 7'ye tam bölünüyor. Sonuç başlangıç değerinden bağımsız.

| Mod | Üçüncü turdan itibaren | Kapsam sonucu |
|---|---|---|
| Kısa, 5 seçenek | Her zaman 0, SAN transferi | Döngüde KV yazma, stake ve okuma seçilmiyor. |
| Normal, 7 seçenek | Her zaman 4, okuma | Döngüde ek yazma, yönetişim ve yeniden başlatma seçilmiyor. |

Beş düğümlü normal testte son turda bütün düğümler 30. bloktaydı ve 30. blok kesinleşmişti. Okumalar da başarılı etkinlik sayıldığı için rapor 120/120 gösterdi. Aynı seçim mantığı gece çalışan iş akışında da var. Bu deneyden sürekli yazma yükü veya yeniden başlatma altında kararlılık sonucu çıkarılamaz.

**Öneri.** Her eylemi belirli aralıklarla garanti eden bir plan kullanın. Seçilen, gönderilen, makbuzu alınan ve sonucu doğrulanan işlemleri türlerine göre ayrı sayın. Zorunlu bir senaryo hiç çalışmadıysa kontrol geçmemeli. Ayrıca `--short --duration` birleşiminde süre seçeneği ayrıştırmadan önce okunduğu için verilen süre 70 saniyeyle değiştiriliyor.

İlgili kod — [eylem seçimi](../cmd/sansoak/activity.go#L58), [sayı üretimi](../cmd/sansoak/state.go#L550), [etkinlik sayacı](../cmd/sansoak/state.go#L502), [süre seçimi](../cmd/sansoak/main.go#L68), [gece testi](../.github/workflows/nightly.yml#L34).

## 3. Orta öncelik — Linux'ta test kurulumu zamanlamaya bağlı

WSL'de önce tam kabul paketi, sonra bağımsız `sansoak --short --nodes 3` aynı hatayla durdu.

```text
stake N1: POST /transaction failed: {'detail': 'insufficient balance'}
```

Kurucu N0, N1'e 500 SAN gönderiyor. Araç N0'ın gördüğü bakiyeyi bekliyor, ardından 100 SAN stake talebini N1 üzerinden gönderiyor. N1'in aynı bakiyeyi görmesi ayrıca beklenmiyor. Bu durum zamanlama sorunuyla uyumlu. İlk iki başarısız denemedeki N1 bakiyesi ölçülmediği için kesin neden açık kalıyor.

Geçici test kopyasında N1'in kendi bakiyesini de bekleyip ölçtüm. O koşuda bakiye ilk okumada zaten günceldi. 39 tur, 46 gönderim ve sıfır başarısız kontrolle tamamlandı. N2 bir örnekte 4. bloktayken diğerleri 24 ve 25'teydi. Sonraki örnekte 32, 33 ve 32'ye geldiler. Ayrı üç kurulum denemesinde ilk stake kabul edildi. Bu sonuçlar sorunun aralıklı olduğuna işaret ediyor.

**Öneri.** Stake öncesi N1 üzerinde bakiye ve blok yüksekliğini doğrulayın. Kurulum başarısızlığını ayrı gösterin. Mevcut araç aynı hatayı hem `state-root convergence` hem `memory bounds` altında raporluyor. Bu iki hata tek başına zincir ayrışması veya bellek artışı kanıtı oluşturmuyor.

İlgili kod — [fonlama ve stake](../cmd/sansoak/state.go#L189), [ortak test sonucu](../cmd/sandevnetcheck/main.go#L471).

## 4. Orta öncelik — Kabul aracı bazı sonuçları olduğundan güçlü gösteriyor

- **Katı mod.** Windows'ta LMDB atlanınca `RESULT: PASS` yazıldı ve süreç 1 döndürdü. [Ekran çıktısı](../cmd/sandevnetcheck/main.go#L106) her zaman `ok(false)` kullanıyor. [Çıkış kodu](../cmd/sandevnetcheck/main.go#L216) kullanıcı seçimini uyguluyor. İkisini tek karardan üretin.
- **On düğümün eşitliği.** [Başlangıç kontrolü](../cmd/sandevnetcheck/main.go#L750) bir blok farkına izin veriyor. En yüksek blokta iki düğümün bulunması ve o yükseklikteki düğümlerin tek kök bildirmesi yeterli. Diğer yükseklikteki kökler ve toplanan uç blok hash'leri karara girmiyor. On düğümün tamamında ortak bir kesinleşmiş blok için hash ve durum kökünü karşılaştırın.
- **Eşzamanlı yerel ağlar.** Beş düğümlü test sürerken başlattığım ilk ek ağda iki API portu çakıştı. İki yeni süreç `bind` hatasıyla çıktı, ancak araç aynı porttaki diğer test düğümünden sağlıklı yanıt aldı. İlk denemeyi eşitlik değerlendirmesinden çıkardım. [Port seçimi](../internal/devnet/devnet.go#L322) ve [sağlık kontrolünde](../cmd/sanup/state.go#L280) beklenen süreç ile ağ kimliğini de denetleyin. Tekrarda ayrı port aralığı ve yerel API adresi kullandım.

## 5. Orta öncelik — Go ve Python kontrat kimliği sınırında ayrılıyor

Basit `x = 1` kontratını doğrudan iki `ContractManager` üzerinde ondalık metin kimlikleriyle yükledim.

| Kimlik | Go | Python |
|---|---|---|
| 2²⁵⁶ − 1 | Kabul | Kabul |
| 2²⁵⁶ | Kabul | Ret |
| 2²⁵⁶ + 1 | Ret | Ret |

[Go](../internal/sanvm/contracts.go#L33) üst sınırda eşitliği kabul ediyor, [Python](../SANVM/ContractManager.py#L31) etmiyor. 256 bit işaretsiz tam sayı için en büyük değer 2²⁵⁶ − 1. Sınır davranışını ortak testle sabitleyin. Bu bulgu yönetici katmanında doğrulandı. Canlı karma ağda bu kimlikle blok ayrışması denenmedi.

## 6. Düşük öncelik — Python testi Windows'ta POSIX dosya izni bekliyor

[smoke_p2.py](../tests/smoke_p2.py#L51) Windows'ta `0o666` okuduğu için `0o600` beklentisini iki kez karşılayamadı. Aynı kimlik testi Linux konteynerinde `0o600` ile geçti. Windows'ta erişimi değerlendirmek için ACL tabanlı bir kontrol kullanın. Bu sonuçtan dosyanın kimlerce okunabildiği çıkarılamaz. İlk koşuda OpenSSL bulunmadı. Tekrarında OpenSSL yolunu ekledim ve TLS kontrolleri geçti. Pytest temizliğinde ayrıca Windows geçici dizin bağlantısı için `WinError 5` uyarısı görüldü.

## Başarılı işlevsel kontroller

- **10 düğüm ve NFT.** Ayrı portlarla 10 Go süreci başlattım. Kurucu 100 SAN stake etti. SANRC721 dağıtımı, başlatma ve ilk NFT üretiminden sonra 10/10 düğüm 6. blokta aynı sahip, uç blok hash'i ve durum kökünü bildirdi. N9'u durdurup transferi gönderdim, sonra N9'u yeniden başlattım. 10/10 düğüm 8. blokta birleşti, kesinleşmiş yükseklik 8 oldu. N9'da gönderici ve alıcı bakiyeleri sırasıyla 0 ve 1'di. Son uç blok `14fd1694…5eb000c`, durum kökü `7b7b518f…2218a82`.
- **SANRC20.** İki VM'de 10.000 başlangıç arzı üzerinden transfer, onay, vekâleten transfer, yakım ve üretimi kontrol ettim. Kalan izin 25, bakiyeler 9.500, 425 ve 100 oldu. Toplamları 10.025 olan arzla eşleşti. Üç düğümlü standart testte ayrıca 150 token transferi ve 500 token üretimi geçti.
- **AMM.** İki VM'de 30 baz puan ücret, iki likidite sağlayıcısı ve 100 birim girişle 99 birim çıktı aldım. İkinci sağlayıcı paylarını çekince rezervler 1.000.091 ve 999.910, kalan LP payı 0 oldu. Örneğin iç muhasebesi kontrol edildi. Ayrı token kontratları arasında gerçek mutabakat kapsam dışındaydı.
- **Uyumluluk.** Go ağı, Go kurucuya Python katılımı, Python kurucuya Go katılımı ve üç karma düğüm senaryoları geçti. SANRC20 ile stake çekimi, yönetişim ve yalnızca gRPC üzerinden Python kurucuya katılım alt testleri atlandı. [Uyumluluk politikası](interop.md) gereği karma testlerde eski protokol desteği açıktı.

## Tekrar çalıştırma

Aşağıdaki ana kontrolleri temiz bir kopyada sırayla çalıştırın. Linux komutları GCC ve cgo kullanıyor. Ek 10 düğümlü NFT deneyi ve tanı amaçlı bekleme değişikliği standart pakete dâhil değil.

```sh
go vet ./...
go run ./cmd/sandevnetcheck --strict --verbose
go run ./cmd/sansoak --nodes 5 --duration 120s --interval 1s
go test -tags interop ./internal/netnode -run TestInterop -count=1 -v -timeout 15m
CGO_ENABLED=1 go test -tags lmdb ./internal/ledger/... -count=1
CGO_ENABLED=1 go test -race ./internal/netnode ./internal/ledger ./internal/api ./internal/sdk -count=1
python -m pytest -ra -o addopts= --tb=short
```

Testler aynı bilgisayardaki geçici kopyalarda ve test kimlikleriyle yürütüldü. Hazır araçların bazıları REST dinleyicisini varsayılan `0.0.0.0` adresinde açtı. Son NFT deneyi `127.0.0.1` ile çalıştı. Windows'ta kurulu pytest 8.3.4 ve Ruff 0.16.2 kullanıldı. Bunlar geliştirme dosyasında belirtilen sürümlerden farklı. Mevcut düğüm verilerine ve uygulama kaynaklarına değişiklik yapılmadı. Çalışma yerel işlev, uyumluluk ve kısa süreli kararlılık testlerini kapsıyor. Çok sunuculu uzun süreli çalışma, bağımsız güvenlik denetimi ve ana ağ uygunluğu değerlendirilmedi.
