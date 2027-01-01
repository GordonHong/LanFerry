import AppKit
import Carbon
import CoreImage
import ServiceManagement
import UserNotifications

struct Entry: Decodable {
    let id: String
    let kind: String
    let guest: Bool?
    let name: String?
    let text: String?
    let created: Int64
}
struct Snapshot: Decodable {
    let version: Int64
    let items: [Entry]?
    let code: String
    let urls: [String]
    let key: String
}

final class Desktop: NSObject, NSMenuDelegate, UNUserNotificationCenterDelegate {
    private let defaults = UserDefaults.standard
    private let queue = DispatchQueue(label: "local.jinchuan.save", qos: .utility)
    private let session = URLSession(configuration: .ephemeral)
    private var root: URL!
    private var key = ""
    private var version: Int64 = 0
    private var current: Snapshot?
    private var entries = [Entry]()
    private var refreshing = false
    private var loggedIn = false
    private var seen = Set<String>()
    private let start = Int64(Date().timeIntervalSince1970 * 1000)
    private var shortcut: EventHotKeyRef?
    private var eventHandler: EventHandlerRef?
    private weak var status: NSStatusItem?
    private let prefs = NSMenu()
    private let recent = NSMenu()
    private let storage = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("Jinchuan")

    func install(_ menu: NSMenu, _ status: NSStatusItem) {
        self.status = status
        defaults.register(defaults: ["confirmSend":true])
        UNUserNotificationCenter.current().delegate = self
        add(menu, "显示连接二维码", #selector(showCode))
        menu.addItem(.separator())
        add(menu, "发送剪贴板内容", #selector(sendClipboard))
        add(menu, "最近的传输", nil).submenu = recent
        recent.delegate = self
        add(menu, "偏好设置", nil).submenu = prefs
        prefs.delegate = self
        var event = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        InstallEventHandler(GetApplicationEventTarget(), { _, _, ptr in
            guard let ptr = ptr else {return OSStatus(eventNotHandledErr)}
            let app = Unmanaged<Desktop>.fromOpaque(ptr).takeUnretainedValue()
            DispatchQueue.main.async { app.sendClipboard() }
            return noErr
        }, 1, &event, Unmanaged.passUnretained(self).toOpaque(), &eventHandler)
        if defaults.bool(forKey: "globalShortcut") { enableShortcut() }
    }
    @discardableResult
    private func add(_ menu: NSMenu, _ title: String, _ action: Selector?, _ enabled: Bool = false) -> NSMenuItem {
        let item = menu.addItem(withTitle: title, action: action, keyEquivalent: "")
        item.target = self
        item.state = enabled ? .on : .off
        return item
    }
    func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()
        if menu === recent {
            if entries.isEmpty { add(menu, "暂无传输记录", nil) }
            for v in entries.prefix(8) {
                let label = String((v.name ?? v.text ?? "").prefix(28)).replacingOccurrences(of:"\n",with:" ")
                let action = v.kind == "file" ? "另存" : "复制"
                add(menu, action + "  ·  " + label, #selector(receive(_:))).representedObject = v.id
            }
            return
        }
        add(menu, "全局发送快捷键  ⌃⌥⌘V", #selector(toggleShortcut), shortcut != nil)
        add(menu, "发送剪贴板前确认", #selector(toggleConfirm), defaults.bool(forKey:"confirmSend"))
        add(menu, "接收通知", #selector(toggleNotifications), defaults.bool(forKey:"notifications"))
        add(menu, "登录时启动", #selector(toggleLogin), SMAppService.mainApp.status == .enabled)
        menu.addItem(.separator())
        add(menu, "选择自动保存文件夹…", #selector(chooseFolder))
        if let folder = defaults.string(forKey:"saveFolder") {
            add(menu, "打开保存位置 · " + URL(fileURLWithPath:folder).lastPathComponent, #selector(openFolder))
            add(menu, "关闭自动保存", #selector(stopSaving))
        }
    }
    private func enableShortcut() {
        let id = EventHotKeyID(signature: 0x4A434E31, id: 1)
        let flags = UInt32(controlKey | optionKey | cmdKey)
        if eventHandler == nil || RegisterEventHotKey(UInt32(kVK_ANSI_V),flags,id,GetApplicationEventTarget(),0,&shortcut) != noErr {
            alert("快捷键未启用", "请检查 ⌃⌥⌘V 是否已被其他应用占用。")
        }
    }
    @objc private func toggleShortcut() {
        if let ref = shortcut { UnregisterEventHotKey(ref); shortcut = nil }
        else { enableShortcut() }
        defaults.set(shortcut != nil,forKey:"globalShortcut")
    }
    @objc private func toggleConfirm() {
        defaults.set(!defaults.bool(forKey:"confirmSend"),forKey:"confirmSend")
    }
    @objc private func toggleLogin() {
        do {
            let app = SMAppService.mainApp
            if app.status == .enabled { try app.unregister() }
            else if app.status == .requiresApproval { SMAppService.openSystemSettingsLoginItems() }
            else {
                try app.register()
                if app.status == .requiresApproval { SMAppService.openSystemSettingsLoginItems() }
            }
        } catch { alert("登录项设置失败",error.localizedDescription) }
    }
    @objc private func toggleNotifications() {
        if defaults.bool(forKey:"notifications") {defaults.set(false,forKey:"notifications");return}
        UNUserNotificationCenter.current().requestAuthorization(options:[.alert,.sound]) { allowed,_ in
            DispatchQueue.main.async {
                self.defaults.set(allowed,forKey:"notifications")
                if !allowed { self.alert("通知未开启","请在系统设置的「通知」中允许近传发送通知。") }
            }
        }
    }
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner,.sound])
    }
    @objc private func chooseFolder() {
        NSApp.activate(ignoringOtherApps:true)
        let panel = NSOpenPanel()
        panel.message = "来自其他设备的新图片和文件将自动另存到此处。请仅在可信网络开启。"
        panel.canChooseFiles = false
        panel.canChooseDirectories = true
        panel.canCreateDirectories = true
        panel.prompt = "启用自动保存"
        if panel.runModal() == .OK, let url = panel.url {
            guard url.resolvingSymlinksInPath().path != storage.resolvingSymlinksInPath().path else {
                alert("请选择其他位置","不能使用近传内部的数据目录。");return
            }
            defaults.set(url.path, forKey:"saveFolder")
        }
    }
    @objc private func stopSaving() { defaults.removeObject(forKey:"saveFolder") }
    @objc private func openFolder() {
        if let path = defaults.string(forKey:"saveFolder"){NSWorkspace.shared.open(URL(fileURLWithPath:path))}
    }
    private func alert(_ title:String,_ text:String) {
        NSApp.activate(ignoringOtherApps:true)
        let panel=NSAlert()
        panel.messageText=title;panel.informativeText=text
        panel.runModal()
    }
    func connect(_ url:URL) {
        key = url.fragment ?? ""
        root = URL(string:"http://127.0.0.1:\(url.port!)/")!
        refresh()
        Timer.scheduledTimer(withTimeInterval:2.5,repeats:true){ [weak self] _ in self?.refresh() }
    }
    private func request(_ path:String, body:Data?=nil, done:@escaping (Int,Data)->Void) {
        guard let root=root,let url=URL(string:"api/"+path,relativeTo:root) else { done(0,Data());return }
        var req=URLRequest(url:url,timeoutInterval:15)
        if let data=body {
            req.httpMethod="POST";req.httpBody=data
            req.setValue("1",forHTTPHeaderField:"X-Jinchuan")
            req.setValue("application/octet-stream",forHTTPHeaderField:"Content-Type")
        }
        session.dataTask(with:req){data,response,_ in
            DispatchQueue.main.async {done((response as? HTTPURLResponse)?.statusCode ?? 0,data ?? Data())}
        }.resume()
    }
    private func refresh(){
        if refreshing || root == nil {return}
        refreshing=true
        if !loggedIn {
            let info = try! JSONEncoder().encode(["key":key,"name":"native"])
            request("join",body:info){status,_ in
                self.refreshing=false
                self.loggedIn=status==204
                if self.loggedIn{self.refresh()}
            }
            return
        }
        request("state?v=\(version)"){status,data in
            self.refreshing=false
            if status==401{self.loggedIn=false;return}
            guard status==200,let snapshot=try? JSONDecoder().decode(Snapshot.self,from:data) else{return}
            self.current=snapshot
            self.version=snapshot.version
            if let next=snapshot.items {
                let new=next.filter{$0.guest==true && $0.created>=self.start && !self.seen.contains($0.id)}
                self.entries=next
                self.seen=Set(next.map{$0.id})
                self.didReceive(new)
            }
        }
    }
    private func didReceive(_ arrivals:[Entry]){
        if arrivals.isEmpty{return}
        if defaults.bool(forKey:"notifications"){
            let content=UNMutableNotificationContent()
            content.title="近传收到 \(arrivals.count) 条新内容"
            content.body="点击菜单栏 ⇄，在「最近的传输」中查看。"
            content.sound = .default
            UNUserNotificationCenter.current().add(UNNotificationRequest(identifier:UUID().uuidString,content:content,trigger:nil))
        }
        guard let folder=defaults.string(forKey:"saveFolder") else{return}
        queue.async{
            var failures=0
            for item in arrivals.reversed() where item.kind != "text" {
                do {try self.save(item,to:URL(fileURLWithPath:folder,isDirectory:true))}
                catch {failures+=1}
            }
            if failures>0{
                DispatchQueue.main.async{self.alert("部分文件未能自动保存","请检查所选文件夹和磁盘空间，或从网页手动下载。")}
            }
        }
    }
    private func source(_ item:Entry)->URL{
        storage.appendingPathComponent(item.id+(item.kind=="text" ? ".json" : ".bin"))
    }
    private func save(_ item:Entry,to folder:URL)throws{
        let fm=FileManager.default
        var name=(item.name ?? "文件") as NSString
        name=name.lastPathComponent as NSString
        if name.hasPrefix(".") || name.length==0 {name=("近传-"+(name as String)) as NSString}
        let ext=name.pathExtension.isEmpty ? "" : "."+name.pathExtension
        var target=folder.appendingPathComponent(name as String)
        var n=2
        while fm.fileExists(atPath:target.path) {
            target=folder.appendingPathComponent(name.deletingPathExtension+" (\(n))"+ext);n+=1
        }
        try fm.copyItem(at:source(item),to:target)
    }
    @objc private func receive(_ sender:NSMenuItem){
        guard let id=sender.representedObject as? String,let item=entries.first(where:{$0.id==id}) else{return}
        let url=source(item)
        do{
            if item.kind=="text"{
                let full=try JSONDecoder().decode(Entry.self,from:Data(contentsOf:url))
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(full.text ?? "",forType:.string)
            } else if item.kind=="image",let image=NSImage(contentsOf:url){
                NSPasteboard.general.clearContents()
                NSPasteboard.general.writeObjects([image])
            } else {
                NSApp.activate(ignoringOtherApps:true)
                let panel=NSOpenPanel();panel.canChooseDirectories=true;panel.canChooseFiles=false
                panel.prompt="保存到此处"
                if panel.runModal() == .OK,let folder=panel.url{
                    queue.async{
                        do{try self.save(item,to:folder)}
                        catch{DispatchQueue.main.async{self.alert("保存失败",error.localizedDescription)}}
                    }
                }
            }
        }catch{alert("读取失败",error.localizedDescription)}
    }
    @objc private func showCode(){
        guard let info=current,let url=info.urls.first else {
            alert("暂时没有连接地址","请连接局域网，或打开近传网页查看连接状态。");return
        }
        let filter=CIFilter(name:"CIQRCodeGenerator")!
        filter.setValue(Data((url+"/#"+info.key).utf8),forKey:"inputMessage")
        guard let qr=filter.outputImage?.transformed(by:CGAffineTransform(scaleX:6,y:6)) else{return}
        let rep=NSCIImageRep(ciImage:qr)
        let image=NSImage(size:rep.size);image.addRepresentation(rep)
        let view=NSImageView(image:image)
        view.imageScaling = .scaleNone
        view.frame=NSRect(x:0,y:0,width:rep.size.width+48,height:rep.size.height+48)
        view.wantsLayer=true;view.layer?.backgroundColor=NSColor.white.cgColor
        let dialog=NSAlert();dialog.messageText="连接码  "+info.code
        dialog.informativeText=url;dialog.accessoryView=view
        dialog.addButton(withTitle:"完成");dialog.addButton(withTitle:"复制地址")
        NSApp.activate(ignoringOtherApps:true)
        if dialog.runModal() == .alertSecondButtonReturn {
            NSPasteboard.general.clearContents();NSPasteboard.general.setString(url,forType:.string)
        }
    }
    @objc private func sendClipboard(){
        guard loggedIn else {alert("服务尚未就绪","请稍后重试。");return}
        let board=NSPasteboard.general
        let path:String,data:Data
        let dialog=NSAlert()
        dialog.messageText="发送到近传共享区？"
        if let image=NSImage(pasteboard:board),let tiff=image.tiffRepresentation,
           let png=NSBitmapImageRep(data:tiff)?.representation(using:.png,properties:[:]){
            let view=NSImageView(image:image)
            view.frame=NSRect(x:0,y:0,width:280,height:180);view.imageScaling = .scaleProportionallyDown
            dialog.accessoryView=view
            data=png;path="file?name=Clipboard-\(Int(Date().timeIntervalSince1970)).png"
            dialog.informativeText="所有连接设备都可以查看这张图片。"
        } else if let text=board.string(forType:.string),!text.trimmingCharacters(in:.whitespacesAndNewlines).isEmpty{
            guard text.unicodeScalars.count<=100000 else {alert("文字超过 10 万字","请分开发送。");return}
            dialog.informativeText=String(text.prefix(160))+(text.count>160 ? "…" : "")
            data=Data(text.utf8);path="text"
        } else {alert("剪贴板里没有可发送的内容","请先复制文字或图片。");return}
        if defaults.bool(forKey:"confirmSend"){
            dialog.addButton(withTitle:"发送");dialog.addButton(withTitle:"取消")
            NSApp.activate(ignoringOtherApps:true)
            guard dialog.runModal() == .alertFirstButtonReturn else{return}
        }
        request(path,body:data){status,reply in
            if status==201{
                self.refresh()
                let btn=self.status?.button
                btn?.image=NSImage(systemSymbolName:"checkmark.circle",accessibilityDescription:"已发送")
                DispatchQueue.main.asyncAfter(deadline:.now()+1.3){
                    btn?.image=NSImage(systemSymbolName:"arrow.left.arrow.right",accessibilityDescription:"近传")
                }
            }else{self.alert("发送失败",String(decoding:reply,as:UTF8.self))}
        }
    }
}
